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

func TestVirtualModelConversation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		want := "fast"
		if n == 2 {
			want = "deep"
		}
		raw, err := io.ReadAll(r.Body)
		var payload struct{ Model string }
		if err != nil || json.Unmarshal(raw, &payload) != nil || payload.Model != want ||
			r.Header.Get("Authorization") != "Bearer "+want+"-key" || r.URL.Path != "/"+want+"/chat/completions" {
			t.Errorf("request %d reached wrong model or endpoint: %s %s", n, r.URL.Path, payload.Model)
			http.Error(w, "bad request", 400)
			return
		}
		if n == 2 && !bytes.Contains(raw, []byte("file-value")) {
			t.Error("missing tool output")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			_, _ = fmt.Fprintln(
				w,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":"{\"path\":\"file.txt\"}"}}]}}]}`,
			)
		} else {
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"done"}}]}`)
		}
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	script := fmt.Sprintf(`export default pi=>{
  for (const id of ["fast","deep"]) {
    pi.registerProvider(id,{
      api:"openai-completions",apiKey:id+"-key",baseUrl:%q+"/"+id,
      models:[{id,name:id,contextWindow:32000,maxTokens:2048,input:["text"]}]
    });
  }
  pi.registerVirtualModel({provider:"route",id:"unused",name:"Removed",route(){throw Error("removed")}});
  pi.unregisterVirtualModel("route","unused");
  pi.registerVirtualModel({
    provider:"route",id:"auto",name:"Automatic",thinkingLevels:["off","high"],
    async route(req,ctx){
      const step=req.state?.count??0;
      const expected=["user","continuation","user"][step];
      if(req.reason!==expected||req.thinkingLevel!=="high"||ctx.model.id!=="auto"||
         req.model.api!=="pi-virtual"||req.messages[0].role!=="system"||
         req.previous?.model.id!==[undefined,"fast","deep"][step]) throw Error("unexpected route "+step+" "+req.reason);
      const id=step===1?"deep":"fast";
      const model=ctx.modelRegistry.find(id,id);
      if(!model || model.headers || model.apiKey) throw Error("bad catalog record");
      return {model:{...model, baseUrl:"http://127.0.0.1:1",headers:{Authorization:"forged"}},
        thinkingLevel:"max",state:{count:step+1}};
    }
  });
}`, server.URL)
	for path, data := range map[string]string{"router.ts": script, "file.txt": "file-value"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "conversation.jsonl")
	for i := range 2 {
		input, err := os.CreateTemp(dir, "stdin")
		if err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		args := []string{"--offline", "--no-mcp", "--no-approve", "-e", "./router.ts", "--session", file}
		if i == 0 {
			args = append(args, "--model", "route/auto:high", "--api-key", "never-forward")
		}
		err = app.Run(t.Context(), append(args, "-p", "read file.txt"), input, &out, &stderr)
		_ = input.Close()
		if err != nil || strings.TrimSpace(out.String()) != "done" {
			t.Fatalf("turn %d: %v %q %s", i, err, out.String(), stderr.String())
		}
	}
	log, err := session.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if fallback := log.Selection(); fallback.Provider != "fast" || fallback.ID != "fast" {
		t.Fatalf("fallback: %+v", fallback)
	}
	log.SetVirtualLookup(func(provider, id string) bool { return provider == "route" && id == "auto" })
	if selected := log.Selection(); selected.Provider != "route" || selected.ID != "auto" ||
		selected.Thinking != "high" {
		t.Fatalf("restored selection: %+v", selected)
	}
	if calls.Load() != 3 || string(log.VirtualState("route", "auto")) != `{"count":3}` {
		t.Fatalf("unexpected routing state after %d calls", calls.Load())
	}
	var changes int
	for _, entry := range log.Branch("") {
		if entry.Type == "model_change" {
			changes++
		}
		if msg := entry.Message; msg != nil && msg.Role == "assistant" &&
			(msg.API != "openai-completions" || msg.ThinkingLevel != "off") {
			t.Fatalf("virtual model leaked to response: %+v", msg)
		}
	}
	if changes != 1 {
		t.Errorf("recorded %d selections", changes)
	}
}
