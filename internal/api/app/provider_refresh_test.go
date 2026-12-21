package app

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

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestRefreshExtensionCatalog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("PI_PROVIDER", "")
	t.Setenv("PI_MODEL", "")
	t.Setenv("PI_API_KEY", "")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("X-Requested") != "catalog" ||
			r.Header.Get("Authorization") != "" {
			t.Error("wrong request", r.URL.Path)
		}
		switch calls.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `[{"id":"one","contextWindow":1024},{"id":"two","contextWindow":2048}]`)
		case 2:
			_, _ = io.WriteString(w, `[{"id":"two","contextWindow":4096},{"id":"three","contextWindow":8192}]`)
		default:
			_, _ = io.WriteString(w, `[{"id":"bad"},{"id":"bad"}]`)
		}
	}))
	defer srv.Close()

	path := filepath.Join(dir, "models.ts")
	src := fmt.Sprintf(`export default pi=>{
  let latest="cached";
  pi.registerProvider({id:"lab",baseUrl:%q,api:"openai-completions",apiKey:"fixture",
   models:[{id:"stale"}],
   getDefaultModelId(){return latest},
   async refreshModels(ctx) {
    if(ctx.signal.aborted)throw Error("aborted");
    if(!ctx.allowNetwork)return [{id:"cached"}];
    const reply=await fetch(ctx.baseUrl+"/models",{headers:{"X-Requested":"catalog"}});
    if(!reply.ok)throw Error("HTTP failure");
    const result=await reply.json();
    latest=result.at(-1).id;
    return result;
   }
  });
 }`, srv.URL+"/v1")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := env.Parse(
		[]string{"--provider", "ollama", "-e", path, "--no-context-files", "--no-approve", "--offline"},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	r := sessionRuntime{ctx: t.Context(), base: o, stderr: io.Discard}
	if err = r.load(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer r.close()
	model := &llm.Client{Provider: "ollama", Model: "demo"}
	control := newController(model)
	control.registry = r.current.options.Registry
	c := chat.New(model, r.current.active, new(session.Log), nil)
	r.bind(c, control)
	check := func(want string, window int) {
		t.Helper()
		entries := control.registry.Custom["lab"].Models
		if len(entries) == 0 || entries[len(entries)-1].ID != want || entries[len(entries)-1].ContextWindow != window {
			t.Fatal(entries)
		}
		if _, ok := control.registry.Custom["lab"].Chat("stale"); ok {
			t.Fatal("retained superseded static model")
		}
	}
	check("cached", 0)
	if calls.Load() != 0 {
		t.Fatal("network access in offline mode")
	}
	r.base.Offline = false
	if err = c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("two", 2048)
	if err = c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("three", 8192)
	if _, ok := control.registry.Custom["lab"].Chat("one"); ok {
		t.Fatal("removed model survived reload")
	}
	if m, ok := model.Lookup("lab", "two"); !ok || m.ContextWindow != 4096 {
		t.Fatal("stale client lookup", m.ID, m.ContextWindow)
	}
	before := r.current
	if err = c.Reload(t.Context()); err == nil || !strings.Contains(err.Error(), "unique") {
		t.Fatal("invalid catalog was accepted", err)
	}
	if r.current != before {
		t.Fatal("partial reload replaced live runtime")
	}
	check("three", 8192)
}
