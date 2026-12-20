package env

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestRegionalOpenRouterEndpoint(t *testing.T) {
	const provider = "openrouter"
	const region = "https://us.openrouter.ai/api/v1"
	t.Setenv("OPENROUTER_API_KEY", "region-test")
	r := Registry{Custom: map[string]CustomProvider{provider: {BaseURL: region + "/"}}}
	if !r.Authenticated(provider) || r.routerKey() != "region-test" {
		t.Fatal("missing regional key")
	}
	for m := range catalog.ProviderChats(provider) {
		endpoint, err := r.Resolve(provider, m.ID, "")
		if err != nil || endpoint.API != m.API || endpoint.URL != region || endpoint.Key != "region-test" {
			t.Fatal(m.ID, endpoint.URL, endpoint.API, err)
		}
	}
	t.Setenv("OPENROUTER_API_KEY", "")
	if r.Authenticated(provider) {
		t.Fatal("regional endpoint alone is not a credential")
	}
}

func TestAccountFiltersEveryChatSelector(t *testing.T) {
	dir := t.TempDir()
	const provider = "openrouter"
	t.Setenv("OPENROUTER_API_KEY", "test")
	all := slices.Collect(catalog.ProviderChats(provider))
	if len(all) < 2 {
		t.Fatal("missing bundled fixtures")
	}
	id := all[0].ID
	digest := sha256.Sum256([]byte("pi-go/openrouter/models/user\x00test"))
	raw := fmt.Sprintf(`{"openrouter":{"openRouter":{"fingerprint":"%x","models":{%q:{"context":123}}}}}`, digest, id)
	if err := os.WriteFile(filepath.Join(dir, "models-store.pi-go.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterProviders([]catalog.Registration{{
		ID: provider, Models: []catalog.Model{{ID: id, Name: "Current name", ContextWindow: 999}, {ID: all[1].ID}},
		Recommendation: all[1].ID,
	}}); err != nil {
		t.Fatal(err)
	}
	if r.recommended(provider) != "" {
		t.Fatal("recommended a restricted model")
	}
	if _, ok := r.LookupChat(provider, all[1].ID); ok {
		t.Fatal("blocked model found")
	}
	m, ok := r.LookupChat(provider, id)
	if !ok || m.ContextWindow != 123 || m.Name != "Current name" {
		t.Fatal(m)
	}
	rows := slices.Collect(r.ProviderChats(provider))
	if len(rows) != 1 || rows[0].ID != id || rows[0].ContextWindow != 123 {
		t.Fatal("wrong list", len(rows))
	}
	refs, err := r.modelPool(func(p string) bool { return p == provider })
	if err != nil || len(refs) != 1 || refs[0].id != id {
		t.Fatal("wrong picker", len(refs), err)
	}
	results, err := r.SearchChats("openrouter/")
	if err != nil || len(results) != 1 || results[0].ID != id {
		t.Fatal("wrong search", len(results), err)
	}
	endpoint, err := r.Resolve(provider, "", "")
	if err != nil || endpoint.Model != id {
		t.Fatal("blocked default", endpoint.Model, err)
	}
	r.Custom = map[string]CustomProvider{provider: {BaseURL: "https://proxy.invalid"}}
	if r.routerKey() != "" || r.routerModels() != nil {
		t.Fatal("proxy inherited account")
	}
}
