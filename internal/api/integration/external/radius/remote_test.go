package radius

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

type exchange struct {
	action   string
	status   int
	response string
	want     string
}

func exchanges() []exchange {
	const listing = `{"batches":[{"after":0,"to":4,"device":"server","archive":true}],"snapshots":[4]}`
	const malformed = `"malformed"`
	return []exchange{
		{"upload", 201, "", `{"type":"created"}`},
		{
			"upload",
			409,
			`{"error":{"code":"slot_taken","details":{"to":4,"device":"pc"}}}`,
			`{"type":"exists","to":4,"device":"pc"}`,
		},
		{"upload", 409, `{"error":{"code":"not_head","details":{"head":0}}}`, `{"type":"not_head","head":0}`},
		{
			"upload",
			409,
			`{"error":{"code":"slot_content_mismatch","details":{"to":2}}}`,
			`{"type":"not_head","head":2}`,
		},
		{"upload", 409, `{"error":{"code":"next_id_regression","details":{"head":3}}}`, `{"type":"not_head","head":3}`},
		{"upload", 409, `{"error":{"code":"slot_taken","details":{"to":-1}}}`, `{"status":409,"code":"slot_taken"}`},
		{"list", 404, "", `{"batches":[],"snapshots":[]}`},
		{"list", 200, listing, listing},
		{"list", 200, `{"batches":[{"after":null,"to":1,"device":"pc"}],"snapshots":[]}`, malformed},
		{"list", 200, `{"batches":[],"snapshots":[9007199254740992]}`, malformed},
		{
			"page",
			200,
			`{"sessions":[{"id":"a","head":0,"meta":null}],"cursor":9,"more":true}`,
			`{"sessions":[{"id":"a","head":0}],"cursor":"9","more":true}`,
		},
		{
			"next",
			200,
			`{"sessions":[{"id":"b","head":4,"meta":{"title":"Hi"},"headDevice":"pc","headAt":7}],"cursor":10,"more":false}`,
			`{"sessions":[{"id":"b","head":4,"meta":{"title":"Hi"},"headDevice":"pc","headAt":7}],"cursor":"10","more":false}`,
		},
		{"page", 200, `{"sessions":[{"id":"a","head":1,"headAt":"today"}],"cursor":3,"more":false}`, malformed},
		{"page", 200, `{"sessions":[{"id":"a","head":1,"meta":[]}],"cursor":3,"more":false}`, malformed},
		{"meta", 200, `{"title":"Тест"}`, `{"title":"Тест"}`},
		{"meta", 404, "", "null"},
		{"meta", 200, `[]`, malformed},
		{"update", 204, "", "null"},
		{"batch", 200, "batch", `"batch"`},
		{"snapshot", 200, "part", `"part"`},
		{"batch", 404, "", "null"},
		{"snapshot", 404, "", "null"},
		{"delete", 204, "", "null"},
		{"delete", 409, `{"error":{"code":"protocol_too_old"}}`, `{"status":409,"code":"protocol_too_old"}`},
		{"meta", 503, "offline", `{"status":503}`},
	}
}

func action(ctx context.Context, r *Remote, name string) (any, error) {
	const id = "тест/一"
	switch name {
	case "upload":
		return r.PutBatch(
			ctx,
			id,
			chord.BatchInfo{After: 1, To: 4, Archive: true, Device: "ignored"},
			bytes.NewReader([]byte{1, 2, 3}),
		)
	case "list":
		return r.List(ctx, id)
	case "page":
		return r.Sessions(ctx, "")
	case "next":
		return r.Sessions(ctx, "9")
	case "meta":
		return r.GetMeta(ctx, id)
	case "update":
		return nil, r.PutMeta(ctx, id, map[string]any{"title": "Тест"})
	case "delete":
		return nil, r.DeleteSession(ctx, id)
	case "snapshot", "batch":
		var body io.ReadCloser
		var err error
		if name == "batch" {
			body, err = r.GetBatch(ctx, id, 1)
		} else {
			body, err = r.GetSnapshot(ctx, id, 4)
		}
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(body)
		return string(data), errors.Join(err, body.Close())
	default:
		return nil, fmt.Errorf("unknown action %q", name)
	}
}

func normalize(t *testing.T, v any, err error) any {
	t.Helper()
	var status *Error
	switch {
	case err == nil:
		return v
	case errors.Is(err, ErrMalformed):
		return "malformed"
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.As(err, &status):
		out := map[string]any{"status": status.Status}
		if status.Code != "" {
			out["code"] = status.Code
		}
		return out
	default:
		t.Fatal(err)
	}
	return nil
}

type trace struct{ method, path, auth, protocol, kind, body string }

func TestRadiusWire(t *testing.T) {
	tests := exchanges()
	var mu sync.Mutex
	var requests []trace
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		i := len(requests) % len(tests)
		requests = append(
			requests,
			trace{
				r.Method,
				r.RequestURI,
				r.Header.Get("Authorization"),
				r.Header.Get("Pi-Sync-Protocol"),
				r.Header.Get("Content-Type"),
				string(raw),
			},
		)
		mu.Unlock()
		w.WriteHeader(tests[i].status)
		if tests[i].response != "" {
			_, _ = io.WriteString(w, tests[i].response)
		}
	}))
	defer server.Close()
	serial := 0
	remote := &Remote{Access: func(context.Context) (Access, error) {
		serial++
		return Access{Gateway: server.URL, ServerID: "test server", Token: fmt.Sprintf("fixture-%d", serial)}, nil
	}}
	var actions []string
	var results []any
	for i, c := range tests {
		actions = append(actions, c.action)
		v, err := action(t.Context(), remote, c.action)
		raw, err := json.Marshal(normalize(t, v, err))
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if json.Unmarshal(raw, &got) != nil || json.Unmarshal([]byte(c.want), &want) != nil ||
			!reflect.DeepEqual(got, want) {
			t.Fatalf("%d: got %s, want %s", i, raw, c.want)
		}
		results = append(results, got)
	}
	mu.Lock()
	goTrace := slices.Clone(requests)
	mu.Unlock()
	for i, req := range goTrace {
		if req.auth != fmt.Sprintf("Bearer fixture-%d", i+1) || req.protocol != "1" {
			t.Fatal(req)
		}
	}
	if len(goTrace) != len(tests) ||
		goTrace[0].path != "/v1/servers/test%20server/sync/sessions/%D1%82%D0%B5%D1%81%D1%82%2F%E4%B8%80/batches/1?to=4&archive=1" {
		t.Fatal(goTrace)
	}
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		return
	}
	raw, err := json.Marshal(actions)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "chord-radius.mjs")
	cmd := exec.CommandContext(
		t.Context(),
		"node",
		"--no-warnings",
		"--experimental-strip-types",
		script,
		root,
		server.URL,
	)
	cmd.Stdin = bytes.NewReader(raw)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(output))
	}
	var pi []any
	if err := json.Unmarshal(output, &pi); err != nil || len(pi) != len(tests) {
		t.Fatal(err, string(output))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2*len(tests) {
		t.Fatal(len(requests))
	}
	for i, want := range pi {
		if !reflect.DeepEqual(results[i], want) {
			t.Fatalf("%d: %v vs Pi %v", i, results[i], want)
		}
		if other := requests[i+len(tests)]; goTrace[i] != other {
			t.Fatalf("%d: %+v vs Pi %+v", i, goTrace[i], other)
		}
	}
}
