package app

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
)

func TestSwitchRoutesWithinProvider(t *testing.T) {
	c := &llm.Client{
		Provider: "opencode",
		Model:    "kimi-k3.1-pro",
		API:      "openai-completions",
		Key:      "test",
		BaseURL:  "https://opencode.ai/inference/openai/v1",
	}
	control := newController(c)
	c.SessionID = "active"
	for _, tc := range []struct{ id, api, path string }{
		{"gemini-3.5-flash", "google-generative-ai", "google/v1beta"},
		{"claude-fable-5", "anthropic-messages", "anthropic/v1"},
		{"gpt-5", "openai-responses", "openai/v1"},
		{"kimi-k3.1-pro", "openai-completions", "openai/v1"},
	} {
		m, err := control.Select("opencode", tc.id)
		if err != nil || m.API != tc.api || c.API != tc.api || c.BaseURL != "https://opencode.ai/inference/"+tc.path ||
			c.Key != "test" ||
			c.SessionID != "active" {
			t.Fatal(tc, m.API, c.BaseURL, err)
		}
	}
	control.initial.BaseURL = "https://private.invalid"
	control.fixedEndpoint = true
	if _, err := control.Select(
		"opencode",
		"claude-fable-5",
	); err != nil || c.BaseURL != control.initial.BaseURL ||
		c.API != "openai-completions" {
		t.Fatal(c.API, c.BaseURL, err)
	}
}
