package env

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestBundledChatRoutes(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AZURE_OPENAI_BASE_URL", "https://demo.openai.azure.com")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "account")
	t.Setenv("CLOUDFLARE_GATEWAY_ID", "gateway")
	models, err := catalog.Search("chat", "")
	if err != nil {
		t.Fatal(err)
	}
	var r Registry
	var covered int
	for _, m := range models {
		if _, ok := providerPresets[m.Provider]; !ok {
			t.Errorf("missing provider preset %s", m.Provider)
			continue
		}
		e, err := r.Resolve(m.Provider, m.ID, "test")
		if err != nil || e.Model != m.ID || e.Key != "test" || e.API != m.API {
			t.Errorf("%s/%s protocol %q, want %q (%v)", m.Provider, m.ID, e.API, m.API, err)
		}
		covered++
	}
	if covered != len(models) || covered == 0 {
		t.Errorf("covered %d entries, check changes against the pinned catalog", covered)
	}
	t.Logf("%d of %d chat entries resolved with the catalog protocol", covered, len(models))
}

func TestGatewayResolution(t *testing.T) {
	dir := t.TempDir()
	data := `{"cloudflare-ai-gateway":{"type":"api_key","key":"stored","env":{"CLOUDFLARE_ACCOUNT_ID":"acct"}}}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDFLARE_API_KEY", "env-key")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "account")
	t.Setenv("CLOUDFLARE_GATEWAY_ID", "gw-1")
	r, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ provider, id, api, url, key string }{
		{"cloudflare-ai-gateway", "claude-fable-5", "anthropic-messages", "https://gateway.ai.cloudflare.com/v1/acct/gw-1/anthropic/v1", "stored"},
		{"cloudflare-ai-gateway", "gpt-4.1", "openai-responses", "https://gateway.ai.cloudflare.com/v1/acct/gw-1/openai", "stored"},
		{"cloudflare-ai-gateway", "", "openai-completions", "https://gateway.ai.cloudflare.com/v1/acct/gw-1/compat", "stored"},
		{"cloudflare-workers-ai", "", "openai-completions", "https://api.cloudflare.com/client/v4/accounts/account/ai/v1", "env-key"},
	} {
		e, err := r.Resolve(tc.provider, tc.id, "")
		if err != nil || e.URL != tc.url || e.API != tc.api || e.Key != tc.key || !r.Authenticated(tc.provider) {
			t.Fatal(tc.provider, e.URL, e.API, err)
		}
	}
	for _, bad := range []string{"", "..", "not/valid", "gateway?other=1"} {
		t.Setenv("CLOUDFLARE_GATEWAY_ID", bad)
		if _, err := r.Resolve(
			"cloudflare-ai-gateway",
			"",
			"",
		); err == nil ||
			r.Authenticated("cloudflare-ai-gateway") {
			t.Error("allowed gateway", bad)
		}
	}
}

func TestPlanKeyPrecedence(t *testing.T) {
	var r Registry
	t.Setenv("QWEN_TOKEN_PLAN_API_KEY", "shared")
	t.Setenv("QWEN_TOKEN_PLAN_TEAM_API_KEY", "")
	t.Setenv("QWEN_TOKEN_PLAN_INDIVIDUAL_API_KEY", "own")
	for provider, key := range map[string]string{"qwen-token-plan": "shared", "qwen-token-plan-individual": "own"} {
		e, err := r.Resolve(provider, "", "")
		if err != nil || e.Key != key || !r.Authenticated(provider) {
			t.Fatal(provider, err)
		}
	}
	snapshot := Providers()
	delete(snapshot, "opencode")
	if !r.Has("opencode") {
		t.Fatal("provider presets mutated")
	}
}
