package env

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestProviderRegistrationIsAtomic(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("OPENAI_API_KEY", "test")
	r, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	provider := catalog.Registration{
		ID: "custom", API: "openai-completions", BaseURL: "http://localhost:9000/v1",
		Models: []catalog.Model{{ID: "first"}, {ID: "second"}}, Recommendation: "second",
	}
	if err := r.RegisterProviders(
		[]catalog.Registration{provider, {ID: "openai", BaseURL: "https://another.invalid"}},
	); err == nil {
		t.Fatal("account redirect accepted")
	}
	if r.Has("custom") {
		t.Fatal("published partial batch")
	}
	if err := r.RegisterProviders(
		[]catalog.Registration{provider, {ID: "openai", Recommendation: "unknown"}},
	); err != nil {
		t.Fatal(err)
	}
	if got := r.initialModel(); got.Provider != "openai" || got.ID != providerPresets["openai"].Model {
		t.Fatal(got)
	}
	t.Setenv("OPENAI_API_KEY", "")
	if got := r.initialModel(); got.Provider != "custom" || got.ID != "second" {
		t.Fatal(got)
	}
	reloaded, err := r.Reload(t.TempDir())
	if err != nil || reloaded.initialModel().ID != "second" {
		t.Fatal("registration lost", err)
	}
	if err := r.RegisterProviders([]catalog.Registration{{ID: "custom", Recommendation: "unknown"}}); err != nil {
		t.Fatal(err)
	}
	if got := r.initialModel(); got.ID != "first" {
		t.Fatal("unknown recommendation accepted", got)
	}
}
