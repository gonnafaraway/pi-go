package coding

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
)

func TestSwitchRetainsReloadedPrompt(t *testing.T) {
	const name = "github-copilot"
	client := llm.Client{
		Provider: name,
		Model:    "gpt-5.3-codex",
		API:      "openai-responses",
		BaseURL:  config.Providers()[name].URL,
		System:   "before",
	}
	controller := newController(&client)
	client.System = "after"
	if _, err := controller.Select(
		name,
		"claude-sonnet-4.6",
	); err != nil || client.API != "anthropic-messages" ||
		client.System != "after" {
		t.Fatal(client.API, client.System, err)
	}
	if _, err := controller.Select(
		name,
		"gemini-4-neon",
	); err != nil || client.API != "openai-completions" ||
		client.System != "after" {
		t.Fatal(client.API, client.System, err)
	}
}
