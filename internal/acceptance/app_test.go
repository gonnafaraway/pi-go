package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

func TestCodingSession(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("input.txt", []byte("the answer is 42"), 0o600); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong request")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch requests.Add(1) {
		case 1:
			_, _ = fmt.Fprintln(
				w,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":"{\"path\":"}}]}}]}`,
			)
			_, _ = fmt.Fprintln(
				w,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"input.txt\"}"}}]}}]}`,
			)
		case 2:
			if !bytes.Contains(data, []byte("the answer is 42")) ||
				!bytes.Contains(data, []byte(`"tool_call_id":"a"`)) {
				t.Errorf("missing result: %s", data)
			}
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"42"}}]}`)
		case 3:
			if !bytes.Contains(data, []byte(`"content":"42"`)) {
				t.Error("lost history")
			}
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"yes"}}]}`)
		default:
			t.Error("unexpected request")
		}
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	file := filepath.Join(dir, "test.jsonl")
	for i, want := range []string{"42\n", "yes\n"} {
		input, err := os.CreateTemp(dir, "stdin")
		if err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		argv := []string{
			"--provider",
			"openai",
			"--base-url",
			server.URL + "/v1",
			"--api-key",
			"test",
			"--session",
			file,
			"-p",
			"read input.txt",
		}
		err = app.Run(t.Context(), argv, input, &out, &stderr)
		_ = input.Close()
		if err != nil || out.String() != want {
			t.Fatalf("turn %d: %v %q %s", i, err, out.String(), stderr.String())
		}
	}
	_, messages, err := session.Open(dir, "", true, false)
	if err != nil || len(messages) != 6 {
		t.Fatalf("history: %v %v", messages, err)
	}
}

func TestRPC(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	input, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	if _, err = input.WriteString("{\"type\":\"get_state\",\"id\":\"1\"}\n{\"type\":\"unsupported\"}\n"); err != nil {
		t.Fatal(err)
	}
	if _, err = input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = app.Run(
		t.Context(),
		[]string{"--mode", "rpc", "--provider", "ollama", "--no-session"},
		input,
		&out,
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatal(out.String())
	}
	for i, s := range lines {
		var r struct {
			Success bool
			ID      string
		}
		if err = json.Unmarshal([]byte(s), &r); err != nil || r.Success != (i == 0) || i == 0 && r.ID != "1" {
			t.Fatal(s)
		}
	}
}
