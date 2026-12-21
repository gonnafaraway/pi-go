package app

import (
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

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
)

func loadTestRouter(
	t *testing.T,
	path, provider, id string,
	profile map[string]env.CustomProvider,
) (*extensions.Set, catalog.RouteRequest) {
	t.Helper()
	runtime, _, control := loadDiscoveryFixture(t, t.TempDir(), path)
	control.registry = runtime.current.options.Registry
	control.registry.Custom = profile
	control.client.HTTP = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	control.initial.HTTP = control.client.HTTP
	control.client.DisableRetry = true
	model, err := control.Select(provider, id)
	if err != nil {
		t.Fatal(err)
	}
	return runtime.current.hooks, catalog.RouteRequest{
		Model: model, Reason: "user", Thinking: "medium",
		Messages: agent.WireMessages([]agent.Message{{Role: "user", Content: agent.Text("complex task")}}),
	}
}

func TestUpstreamJevRouter(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	t.Chdir(t.TempDir())
	file := filepath.Join(root, "packages", "coding-agent", "examples", "extensions", "jev-router.ts")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/v1/systemone" || r.Header.Get("Authorization") != "Bearer jev-key" ||
			!strings.Contains(string(body), `"prompt":"complex task"`) {
			t.Errorf("classification: %s %s", r.URL.Path, body)
		}
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) > 1 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprint(
			w,
			`{"answers":{"complexity":{"type":"choice","choice":"complex","confidence":0.9,"probabilities":{"complex":0.9,"standard":0.1}}}}`,
		)
	}))
	defer server.Close()
	hooks, req := loadTestRouter(t, file, "jev", "auto", map[string]env.CustomProvider{
		"typesafe": {BaseURL: server.URL + "/v1", APIKey: "jev-key"},
	})
	check := func(want string) json.RawMessage {
		t.Helper()
		route, err := hooks.Route(t.Context(), req)
		if err != nil || route.Model.Provider != "openai-codex" || route.Model.ID != "gpt-5.6-"+want ||
			route.Thinking != "medium" {
			t.Fatalf("want %s, got %+v: %v", want, route, err)
		}
		return route.State
	}
	req.State = check("sol")
	req.Reason = "continuation"
	req.Messages = append(req.Messages, agent.Message{Role: "toolResult", ToolName: "edit", IsError: true})
	check("sol")
	req.Messages = append(req.Messages, agent.Message{Role: "toolResult", ToolName: "write"})
	req.State = check("luna")
	req.Reason = "user"
	check("luna")
	req.State = nil
	check("terra")
	req.Reason = "direct"
	check("luna")
	if calls.Load() != 2 {
		t.Fatalf("classified %d requests", calls.Load())
	}
}

func TestTypedModelOperations(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, "typed.ts")
	code := `export default pi=>pi.registerVirtualModel({provider:"route",id:"auto",name:"Test",
  async route(request,ctx) {
    const reg=ctx.modelRegistry;
    const provider="openrouter";
    const id="black-forest-labs/flux-3-1-image";
    const model=reg.findOfType("image",provider,id);
    if (!reg.hasConfiguredAuth(model) || model.headers || model.apiKey ||
        !reg.getModelsOfType("image",provider).some(m=>m.id===id) ||
        !(await reg.getAvailableOfType("image",provider)).some(m=>m.id===id) ||
        reg.getModelOfType("classifier",provider,id)) throw Error("invalid typed catalog");
    const result=await reg.generateImages({...model,baseUrl:"http://127.0.0.1:1"},
      {input:[{type:"text",text:"test"}]},{apiKey:"forged",headers:{Authorization:"forged"}});
    if(result.stopReason!=="stop" || result.output[0]?.data!=="YQ==") throw Error(JSON.stringify(result));
    const failed=await reg.classify({id:"missing",provider},{questions:{}});
    if (failed.stopReason!=="error" || !failed.errorMessage) throw Error("invalid error result");
    return {model:{provider:"fixture",id:"pass"},thinkingLevel:"off"};
  }
})`
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.URL.Path != "/v1/images" || r.Header.Get("Authorization") != "Bearer image-key" ||
			r.Header.Get("X-Profile") != "yes" {
			t.Error("profile access not respected", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"data":[{"b64_json":"YQ==","media_type":"image/png"}]}`)
	}))
	defer server.Close()
	hooks, req := loadTestRouter(t, file, "route", "auto", map[string]env.CustomProvider{
		"openrouter": {
			BaseURL: server.URL + "/v1",
			APIKey:  "image-key",
			Headers: map[string]string{"X-Profile": "yes"},
		},
	})
	route, err := hooks.Route(t.Context(), req)
	if err != nil || route.Model.ID != "pass" || count.Load() != 1 {
		t.Fatal(route, err, count.Load())
	}
}
