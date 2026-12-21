package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/usecase/model"
)

func clearProviderEnv(t *testing.T) {
	t.Helper()
	for _, p := range providerPresets {
		if p.Key != "" {
			t.Setenv(p.Key, "")
		}
	}
	for _, key := range []string{
		"PI_MODEL", "PI_PROVIDER", "PI_API", "PI_API_KEY", "PI_BASE_URL",
		"AWS_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI",
		"AWS_WEB_IDENTITY_TOKEN_FILE", "GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "QWEN_TOKEN_PLAN_API_KEY", "QWEN_TOKEN_PLAN_CN_API_KEY",
	} {
		t.Setenv(key, "")
	}
}

func TestAutomaticProviderSelection(t *testing.T) {
	clearProviderEnv(t)
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("GEMINI_API_KEY", "google-only")
	for _, tc := range []struct {
		args          []string
		provider, key string
	}{
		{nil, "google", "google-only"},
		{[]string{"--api-key", "direct"}, "openai", "direct"},
		{[]string{"--base-url", "http://localhost:9000/v1"}, "openai", ""},
		{[]string{"--provider", "ollama"}, "ollama", ""},
	} {
		o, err := Parse(tc.args, io.Discard)
		if err != nil || o.Provider != tc.provider || o.Key != tc.key || o.Model != providerPresets[tc.provider].Model {
			t.Fatalf("args %v: got %s/%s, %v", tc.args, o.Provider, o.Model, err)
		}
	}
	t.Setenv("OPENAI_API_KEY", "one")
	t.Setenv("ANTHROPIC_API_KEY", "two")
	o, err := Parse(nil, io.Discard)
	if err != nil || o.Provider != "anthropic" || o.Key != "two" {
		t.Fatal(o.Provider, err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "settings.json"),
		[]byte(`{"defaultProvider":"google","defaultModel":"gemini-4-argon"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	o, err = Parse(nil, io.Discard)
	if err != nil || o.Provider != "google" || o.Key != "google-only" {
		t.Fatal(o.Provider, err)
	}
}

func TestAutomaticCustomModel(t *testing.T) {
	clearProviderEnv(t)
	r := Registry{Custom: map[string]CustomProvider{
		"local": {
			BaseURL: "http://localhost:9090/v1",
			Models:  []catalog.Model{{Type: "image", ID: "skip"}, {ID: "local-chat"}},
		},
	}}
	if model := r.initialModel(); model.Provider != "local" || model.ID != "local-chat" {
		t.Fatal(model)
	}
	t.Setenv("COPILOT_GITHUB_TOKEN", "test")
	if model := r.initialModel(); model.Provider != "github-copilot" || model.ID != "gpt-6.1-sol" {
		t.Fatal(model)
	}
}

func TestMissingRecommendation(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("GOOGLE_AI_ULTRA_ACCESS_TOKEN", "test")
	r := Registry{}
	if got := r.initialModel(); got.Provider != "google-ai-ultra" || got.ID != "gemini-3.5-flash-lite" {
		t.Fatal(got)
	}
	t.Setenv("OPENROUTER_API_KEY", "test")
	if got := r.initialModel(); got.Provider != "openrouter" {
		t.Fatal(got)
	}
}

func TestProviderPriorityCoversBundledChats(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range model.Priority() {
		if seen[p] {
			t.Fatalf("duplicate provider %s", p)
		}
		seen[p] = true
		if _, ok := catalog.Lookup(p, providerPresets[p].Model); !ok {
			t.Fatalf("unknown chat default for %s", p)
		}
	}
	refs, err := catalog.ChatReferences()
	if err != nil {
		t.Fatal(err)
	}
	for m := range refs {
		if !seen[m.Provider] {
			t.Fatalf("missing provider %s", m.Provider)
		}
	}
}
