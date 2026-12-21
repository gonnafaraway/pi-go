package config

import (
	"strings"
	"testing"
)

func TestCopilotModelRouting(t *testing.T) {
	reg, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COPILOT_GITHUB_TOKEN", "test")
	for model, api := range map[string]string{"gpt-5.3-codex": "openai-responses", "gemini-4-neon": "openai-completions", "claude-sonnet-4.6": "anthropic-messages"} {
		ep, err := reg.Resolve("github-copilot", model, "")
		if err != nil || ep.API != api || ep.Key != "test" || strings.HasSuffix(ep.URL, "/v1") {
			t.Fatal(model, err, ep.API)
		}
	}
}
