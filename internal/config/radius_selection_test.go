package config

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
)

func TestRadiusRecommendation(t *testing.T) {
	const rows = `{"baseUrl":"https://ignored.invalid","defaultModel":%s,"models":[
 {"id":"first","name":"First","reasoning":false,"input":["text"],"contextWindow":6144,"cost":{},"maxTokens":500},
 {"id":"second","name":"Second","reasoning":true,"input":["text"],"contextWindow":8192,"cost":{},"maxTokens":1000}]}`
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/v1/config" || r.Method != http.MethodGet {
			t.Error(r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer first-account":
			_, _ = fmt.Fprintf(w, rows, `"second"`)
		case "Bearer denied":
			w.WriteHeader(http.StatusForbidden)
		case "Bearer unavailable":
			_, _ = fmt.Fprintf(w, rows, `"missing"`)
		case "Bearer invalid":
			_, _ = fmt.Fprintf(w, rows, `{"id":"second"}`)
		default:
			t.Error("unexpected credential")
			w.WriteHeader(401)
		}
	}))
	defer server.Close()
	for _, key := range []string{"PI_MODEL", "PI_PROVIDER", "PI_API", "PI_API_KEY", "PI_BASE_URL", "PI_OFFLINE"} {
		t.Setenv(key, "")
	}
	t.Setenv("PI_RADIUS_GATEWAY", server.URL)
	t.Setenv("RADIUS_API_KEY", "first-account")
	dir := t.TempDir()
	selectModel := func(args ...string) Options {
		t.Helper()
		flags := append([]string{"--agent-dir", dir, "--no-approve", "--provider", "radius"}, args...)
		o, err := ParseWithProviders(
			flags,
			io.Discard,
			nil,
			func(o *Options) error { return o.DiscoverRadius(t.Context()) },
		)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	live := selectModel()
	if live.Model != "second" || live.BaseURL != server.URL+"/v1" || hits.Load() != 1 {
		t.Fatal(live.Model, live.BaseURL, hits.Load())
	}
	if other, err := live.Registry.Resolve("radius", "", "other"); err != nil || other.Model != "first" {
		t.Fatal("cross-account hint", other.Model, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "models-store.pi-go.json"))
	if err != nil || strings.Contains(string(raw), "defaultModel") || strings.Contains(string(raw), "first-account") {
		t.Fatal("unexpected data in disk cache", err)
	}
	if o := selectModel("--offline"); o.Model != "first" {
		t.Fatal("used account default offline", o.Model)
	}
	if o := selectModel("--model", "first"); o.Model != "first" {
		t.Fatal("overrode explicit model", o.Model)
	}
	if o := selectModel("--api-key", "other"); o.Model != "first" {
		t.Fatal("reused recommendation with another key")
	}
	if hits.Load() != 1 {
		t.Fatal("unexpected discovery", hits.Load())
	}
	if err := os.WriteFile(
		filepath.Join(dir, "settings.json"),
		[]byte(`{"defaultProvider":"radius","defaultModel":"first"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if o := selectModel(); o.Model != "first" || hits.Load() != 1 {
		t.Fatal("ignored saved choice", o.Model, hits.Load())
	}
	t.Setenv("RADIUS_API_KEY", "denied")
	if err := live.Registry.refreshModels(t.Context(), []string{"radius"}, true); err == nil {
		t.Fatal("accepted denied refresh")
	}
	if got := live.Registry.Recommended("radius"); got != "" {
		t.Fatal("stale recommendation", got)
	}
	if rows, ok := live.Registry.radiusModels(); !ok || len(rows) != 2 {
		t.Fatal("lost cached models")
	}
	for _, key := range []string{"unavailable", "invalid"} {
		t.Setenv("RADIUS_API_KEY", key)
		if err := live.Registry.refreshModels(t.Context(), []string{"radius"}, true); err != nil {
			t.Fatal(err)
		}
		if got := live.Registry.Recommended("radius"); got != "" {
			t.Fatal(key, got)
		}
	}
}
