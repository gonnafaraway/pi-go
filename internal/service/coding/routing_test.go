package coding

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/service/inference"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

func TestVirtualModelRetryAndDirect(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if count.Add(1) == 1 {
			http.Error(w, "busy", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	script := fmt.Sprintf(`export default pi=>{
 const api="openai-completions";
 pi.registerProvider("local",{api,baseUrl:%q,models:[{id:"actual",name:"Actual",maxTokens:1234,contextWindow:4567}]});
 pi.registerVirtualModel({provider:"local",id:"auto",name:"Auto",route(r,ctx) {
   const model=ctx.modelRegistry.find("local","actual");
   if (r.reason==="direct") {
     if (r.state!==undefined || r.failed!==undefined) throw Error("direct state leaked");
     return {model,thinkingLevel:"off",state:999};
   }
   if (r.reason==="retry") {
     if(r.previous || r.failed?.model.id!=="actual" || r.failed?.message.stopReason!=="error" ||
       !r.failed.message.errorMessage.includes("429") || r.state?.count!==1) throw Error("retry metadata");
     return {model,thinkingLevel:"off",state:r.state};
   }
   if(r.reason!=="user") throw Error("unexpected request");
   return {model,thinkingLevel:"off",state:{count:1}};
 }});
 pi.on("session_start",()=>pi.registerVirtualModel({
   provider:"local",id:"bad",name:"Bad target",route:()=>({model:{provider:"local",id:"auto"},thinkingLevel:"off"})
 }));
}`, server.URL)
	file := filepath.Join(dir, "model.ts")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	o := config.Options{
		AgentDir:   dir,
		Extensions: []string{file},
		Offline:    true,
		Provider:   "local",
		Model:      "auto",
		API:        catalog.VirtualAPI,
		Thinking:   "off",
		NoRetry:    true,
	}
	ctx := t.Context()
	loader := newExtensionLoader()
	if err := registerProviders(ctx, &o, io.Discard, loader); err != nil {
		t.Fatal(err)
	}
	hooks, err := loader.Bind(ctx, tools.Set{}, o.Extensions, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := inference.NewClient(o.Inference())
	defer client.Socket.Close()
	control := newController(client)
	control.registry = o.Registry
	runtime := &Runtime{ctx: ctx, stderr: io.Discard, current: &runtimeResources{hooks: hooks}}
	model := sessionModel{Client: client, runtime: runtime, control: control}
	log, _, err := session.Open(dir, "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	model.SetJournal(log)
	hooks.SetJournal(log)
	hooks.BindModels(control, control.publishVirtualModels)
	runtime.sessionEvent(ctx, chat.SessionEvent{Type: "session_start", Reason: "startup"})
	history := []agent.Message{{Role: "user", Content: agent.Text("go")}}
	model.BeginTurn()
	if _, err := model.Stream(ctx, history, nil, nil); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected 429: %v", err)
	}
	if _, err := model.Complete(ctx, history, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := model.Stream(ctx, history, nil, nil); err != nil {
		t.Fatal(err)
	}
	if model.ContextSize() != 4567 || model.MaxOutputTokens() != 1234 {
		t.Error("wrong physical limits")
	}
	stateEntries := 0
	for _, entry := range log.Branch("") {
		if entry.CustomType == "pi.virtual-model-state" {
			stateEntries++
		}
	}
	if stateEntries != 1 || string(log.VirtualState("local", "auto")) != `{"count":1}` {
		t.Fatalf("recorded %d states", stateEntries)
	}
	if !control.IsVirtual("local", "bad") {
		t.Fatal("missing dynamic registration")
	}
	if _, err := control.Select("local", "bad"); err != nil {
		t.Fatal(err)
	}
	model.BeginTurn()
	if _, err := model.Stream(ctx, history, nil, nil); err == nil || !strings.Contains(err.Error(), "physical model") {
		t.Errorf("recursive route: %v", err)
	}
	var route catalog.Route
	route.Model.Provider, route.Model.ID, route.Thinking = "local", "missing", "off"
	if _, err := control.physical(route); err == nil {
		t.Error("accepted unknown model")
	}
	if count.Load() != 3 {
		t.Error("invalid route made a request")
	}
}
