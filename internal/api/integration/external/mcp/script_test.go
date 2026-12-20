package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/codemode"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
)

func TestMCPStructuredScriptOutput(t *testing.T) {
	tmp := t.TempDir()
	for _, name := range []string{"TEMP", "TMP", "TMPDIR"} {
		t.Setenv(name, tmp)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int
			Method string
			Params struct{ Arguments struct{ Mode string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var result object
		switch req.Method {
		case "initialize":
			result = object{
				"protocolVersion": "2025-06-18",
				"capabilities":    object{"tools": object{}, "resources": object{}},
			}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = object{
				"tools": []object{
					{
						"name": "get",
						"inputSchema": object{
							"type":       "object",
							"required":   []string{"mode"},
							"properties": object{"mode": object{"type": "string"}},
						},
					},
				},
			}
		case "tools/call":
			calls.Add(1)
			mode := req.Params.Arguments.Mode
			value := "private"
			if mode == "large" {
				value = strings.Repeat("x", outputLimit+500)
			}
			result = object{
				"content":           []object{{"type": "text", "text": value, "extra": "kept"}},
				"structuredContent": object{"count": 17},
				"isError":           mode == "failure",
				"_meta":             object{"trace": "server-only"},
			}
		case "resources/read":
			result = object{"contents": []object{{"uri": "test://a", "text": "read me"}}}
		case "resources/list":
			result = object{"resources": []object{{"uri": "test://a"}}}
		default:
			t.Error(req.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer srv.Close()
	set := liveSet(t, object{"url": srv.URL})
	path := filepath.Join(tmp, "filter.ts")
	source := `export default pi=>{
		pi.on("tool_call", e=>e.input.mode==="block"?{block:true,reason:"blocked"}:undefined);
		pi.on("tool_result", e=>{
			if(e.input.mode==="redact") return {content:[{type:"text",text:"filtered"}]};
			if(e.input.mode==="replace") return {structuredContent:{count:e.structuredContent.structuredContent.count+1}};
		});
		pi.on("tool_result", e=>{
			if(e.input.mode==="redact" && e.structuredContent!==undefined) throw new Error("old data survived");
			if(e.input.mode==="replace") return {structuredContent:{answer:e.structuredContent.count+1}};
		});
	}`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	hooks, err := extensions.New(t.Context(), set, []string{path}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	scripts := codemode.New(hooks)
	run := func(code string) (string, error) {
		raw, _ := json.Marshal(object{"code": code})
		return scripts.Execute(t.Context(), "codemode", raw)
	}
	for _, tc := range []struct{ code, want string }{
		{`const r=await tools.mcp__live__get({mode:"large"}); return [r.content[0].text.length,r.content[0].extra,r.structuredContent.count,"_meta" in r]`, `[20980,"kept",17,false]`},
		{`return (await tools.mcp__live__get({mode:"failure"})).isError`, "true"},
		{`return await tools.mcp__live__get({mode:"redact"})`, "filtered"},
		{`return (await tools.mcp__live__get({mode:"replace"})).answer`, "19"},
		{`return (await tools.read_mcp_resource({server:"live",uri:"test://a"})).contents[0].text`, "read me"},
		{`return (await tools.list_mcp_resources({})).resources[0].server`, "live"},
	} {
		got, err := run(tc.code)
		if err != nil || !strings.HasSuffix(got, "\n"+tc.want) {
			t.Fatalf("%s: %.150s %v", tc.code, got, err)
		}
	}
	if _, err := run(
		`return await tools.mcp__live__get({mode:"block"})`,
	); err == nil ||
		!strings.Contains(err.Error(), "blocked") {
		t.Fatal(err)
	}
	if _, err := run(`return await tools.mcp__live__get({})`); err == nil || calls.Load() != 4 {
		t.Fatal("validation or hook bypass", err, calls.Load())
	}
	if _, err := hooks.Execute(t.Context(), "mcp__live__get", []byte(`{"mode":"failure"}`)); err == nil {
		t.Fatal("model lost the error flag")
	}
}
