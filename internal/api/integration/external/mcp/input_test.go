package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestInputRounds(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "проект #1")
	root := localRoot(dir)
	u, err := url.Parse(root.URI)
	if err != nil || u.Scheme != "file" || u.Fragment != "" || root.Name != "проект #1" ||
		!strings.HasSuffix(u.Path, "/проект #1") {
		t.Fatal(root, err)
	}
	var round atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		i := round.Add(1)
		if req.ID != int64(i) || req.Method != "tools/call" || req.Params["name"] != "inspect" {
			t.Error("wrong request", req)
		}
		meta := req.Params["_meta"].(object)
		if meta["progressToken"] != float64(i) ||
			meta["io.modelcontextprotocol/clientCapabilities"].(object)["roots"] == nil {
			t.Error("missing capability or stale token")
		}
		var result object
		switch i {
		case 1:
			result = object{"resultType": "input_required", "requestState": "one", "inputRequests": object{
				"workspace": object{"method": "roots/list"}, "alive": object{"method": "ping", "params": object{}},
			}}
		case 2:
			input := req.Params["inputResponses"].(object)
			got := input["workspace"].(object)["roots"].([]any)[0].(object)
			if req.Params["requestState"] != "one" || got["uri"] != root.URI || input["alive"] == nil {
				t.Error(req.Params)
			}
			result = object{"resultType": "input_required", "requestState": "two"}
		case 3:
			if req.Params["requestState"] != "two" || len(req.Params["inputResponses"].(object)) != 0 {
				t.Error("stale answers")
			}
			result = object{"resultType": "complete", "done": true}
		default:
			t.Error("extra request")
		}
		_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer srv.Close()
	remote, err := newRemote(config{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	remote.version = statelessVersion
	p := server{root: root, stateless: true, remote: remote}
	params := object{"name": "inspect", "arguments": object{"id": 42}}
	var result struct{ Done bool }
	if err = p.request(
		t.Context(),
		"tools/call",
		params,
		&result,
	); err != nil || !result.Done || round.Load() != 3 ||
		len(params) != 2 {
		t.Fatal(result, err)
	}
}

func TestInvalidInputRounds(t *testing.T) {
	p := server{}
	for _, test := range []struct{ method, body string }{
		{"tools/list", `{"requestState":"x"}`},
		{"tools/call", `{}`},
		{"tools/call", `{"requestState":null}`},
		{"tools/call", `{"inputRequests":{"bad":{"method":"roots/list"}}}`},
		{"prompts/get", `{"inputRequests":{"bad":{"method":"ping","params":null}}}`},
		{"resources/read", `{"inputRequests":{"bad":{"method":"elicitation/create"}}}`},
	} {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(test.body), &raw); err != nil {
			t.Fatal(err)
		}
		if _, err := p.continuation(t.Context(), test.method, raw); err == nil {
			t.Error("accepted", test)
		}
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%d,"result":{"resultType":"input_required","requestState":"again"}}`, calls.Add(1))
	}))
	defer srv.Close()
	remote, err := newRemote(config{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	p.stateless = true
	p.remote = remote
	if err = p.request(
		t.Context(),
		"resources/read",
		nil,
		new(object),
	); err == nil || calls.Load() != 16 ||
		!strings.Contains(err.Error(), "16 rounds") {
		t.Fatal(calls.Load(), err)
	}
}

func TestInboundRequestOverSSE(t *testing.T) {
	var replies atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw object
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Error(err)
			return
		}
		if r.Header.Get("Mcp-Session-Id") != "test" {
			t.Error("missing session")
		}
		if raw["method"] == "tools/call" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, `data: {"jsonrpc":"2.0","id":"server-id","method":"ping"}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"jsonrpc":"2.0","id":1,"result":{"done":true}}`+"\n\n")
			return
		}
		if raw["id"] != "server-id" || raw["result"] == nil || raw["method"] != nil {
			t.Error(raw)
		}
		replies.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	remote, err := newRemote(config{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	remote.session = "test"
	p := server{remote: remote}
	var result struct{ Done bool }
	if err = p.request(
		t.Context(),
		"tools/call",
		object{"name": "tool"},
		&result,
	); err != nil || !result.Done ||
		replies.Load() != 1 {
		t.Fatal(result, err)
	}
}
