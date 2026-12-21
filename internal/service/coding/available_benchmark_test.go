package coding

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
)

// Limit the test to one provider regardless of account settings on the host.
func BenchmarkAvailableModels(b *testing.B) {
	for _, p := range config.Providers() {
		if p.Key != "" {
			b.Setenv(p.Key, "")
		}
	}
	for _, key := range []string{"AWS_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_WEB_IDENTITY_TOKEN_FILE", "GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT", "QWEN_TOKEN_PLAN_API_KEY", "QWEN_TOKEN_PLAN_CN_API_KEY"} {
		b.Setenv(key, "")
	}
	c := newController(&llm.Client{Provider: "openai", Model: "gpt-6.2-sol", API: "openai-responses"})
	models := c.Available()
	for _, m := range models {
		if m.Provider != "openai" {
			b.Fatalf("unexpected provider %q", m.Provider)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := c.Available(); len(got) != len(models) || got[0].ID != "gpt-6.2-sol" {
			b.Fatal("unexpected model list")
		}
	}
	b.ReportMetric(float64(len(models)), "models/op")
}
