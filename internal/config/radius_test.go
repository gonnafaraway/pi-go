package config

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/usecase/model"
)

func TestRadiusCatalogAcrossChatSelectors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/config" || req.Header.Get("Authorization") != "Bearer test-radius" {
			t.Error("wrong config request")
		}
		_, _ = io.WriteString(w, `{"baseUrl":"https://unexpected.invalid/v1","models":[
 {"id":"private-abc","name":"Example","reasoning":true,"input":["text"],"contextWindow":6144,"cost":{},"maxTokens":500}
 ]}`)
	}))
	defer server.Close()
	t.Setenv("RADIUS_API_KEY", "test-radius")
	t.Setenv("PI_RADIUS_GATEWAY", server.URL)
	dir := t.TempDir()
	r, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Disable public endpoints even if the developer has local credentials.
	r.Custom = make(map[string]CustomProvider)
	for _, p := range model.Priority() {
		if p != "radius" {
			r.Custom[p] = CustomProvider{BaseURL: "https://unused.invalid"}
		}
	}
	if err := r.RefreshModels(t.Context()); err != nil {
		t.Fatal(err)
	}
	server.Close()
	cached, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range []Registry{r, cached} {
		if _, ok := reg.LookupChat("radius", providerPresets["radius"].Model); ok {
			t.Fatal("retained public default")
		}
		rows := slices.Collect(reg.ProviderChats("radius"))
		if len(rows) != 1 || rows[0].ID != "private-abc" || rows[0].ContextWindow != 6144 {
			t.Fatal("missing catalog", rows)
		}
		results, err := reg.SearchChats("radius/private")
		if err != nil || len(results) != 1 || results[0].ID != "private-abc" {
			t.Fatal("search", err)
		}
		pool, err := reg.Candidates(func(p string) bool { return p == "radius" })
		if err != nil || len(pool) != 1 || pool[0].ID != "private-abc" {
			t.Fatal("picker", err)
		}
		endpoint, err := reg.Resolve("radius", "", "")
		if err != nil || endpoint.Model != "private-abc" || endpoint.URL != server.URL+"/v1" ||
			endpoint.API != "pi-messages" {
			t.Fatal("wrong gateway default", err)
		}
	}
	t.Setenv("PI_RADIUS_GATEWAY", "https://another.invalid")
	if rows := slices.Collect(cached.ProviderChats("radius")); len(rows) != 0 {
		t.Fatal("foreign catalog entries")
	}
	t.Setenv("PI_RADIUS_GATEWAY", "")
	if _, ok := cached.LookupChat("radius", providerPresets["radius"].Model); !ok {
		t.Fatal("public catalog did not return")
	}
}

func TestRadiusCredentialsStayWithIssuer(t *testing.T) {
	dir := t.TempDir()
	store := oauth.Store{Dir: dir}
	for _, cred := range []oauth.Credential{
		{Type: "api_key", Key: "key"},
		{Type: "oauth", Access: "first", Refresh: "second", Gateway: "https://one.invalid", Expires: time.Now().Add(time.Hour).UnixMilli()},
	} {
		t.Setenv("PI_RADIUS_GATEWAY", "https://one.invalid")
		if err := store.Save(t.Context(), "radius", cred); err != nil {
			t.Fatal(err)
		}
		registry, err := LoadRegistry(dir)
		if err != nil {
			t.Fatal(err)
		}
		endpoint, err := registry.Resolve("radius", "", "")
		if err != nil || endpoint.URL != "https://one.invalid/v1" || endpoint.Key != cred.Key {
			t.Fatal("wrong endpoint", err)
		}
		t.Setenv("PI_RADIUS_GATEWAY", "https://two.invalid")
		if _, err := registry.Resolve("radius", "", ""); err == nil {
			t.Fatal("reused old credential")
		}
		if cred.Type == "oauth" {
			if endpoint.Token == nil {
				t.Fatal("missing OAuth callback")
			}
			if token, err := endpoint.Token(t.Context()); err != nil || token != "first" {
				t.Fatal("issuer changed after confirmation", err)
			}
		}
	}
}

func TestRadiusPreset(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "test-radius")
	for _, key := range []string{"PI_MODEL", "PI_API", "PI_API_KEY", "PI_BASE_URL", "PI_RADIUS_GATEWAY"} {
		t.Setenv(key, "")
	}
	args := []string{"--agent-dir", t.TempDir(), "--no-approve", "--provider", "radius"}
	opts, err := Parse(args, io.Discard)
	if err != nil || opts.API != "pi-messages" || opts.Key != "test-radius" || opts.Model != "deepseek-v4.1-flash" {
		t.Fatal("failed to resolve Radius", err)
	}
	t.Setenv("PI_RADIUS_GATEWAY", "test.example.invalid")
	if _, err := Parse(args, io.Discard); err == nil {
		t.Fatal("used the public default on an unknown gateway")
	}
	gateway, err := Parse(append(args, "--model", "private-chat"), io.Discard)
	if err != nil || gateway.BaseURL != "https://test.example.invalid/v1" || gateway.Key != "test-radius" {
		t.Fatal("wrong Radius gateway", err)
	}
	custom, err := Parse(append(args, "--base-url", "https://example.invalid"), io.Discard)
	if err != nil || custom.Key != "" || custom.Token != nil {
		t.Fatal("credential crossed endpoint", err)
	}
}
