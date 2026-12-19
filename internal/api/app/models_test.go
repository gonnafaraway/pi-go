package app

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
)

func TestSwitchProviderCredentials(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "test-anthropic")
	t.Setenv("OPENAI_API_KEY", "")
	client := llm.Client{Provider: "local", Key: "test-local", BaseURL: "http://localhost:9000/v1", Model: "demo"}
	control := newController(&client)
	if _, err := control.Select("anthropic", "test"); err != nil || client.Key != "test-anthropic" || client.API != "anthropic-messages" {
		t.Fatal("wrong credential or protocol")
	}
	if _, err := control.Select("openai", "test"); err == nil || client.Provider != "anthropic" {
		t.Fatal("unconfigured switch changed model")
	}
	if _, err := control.Select("local", "new"); err != nil || client.Key != "test-local" || client.BaseURL != "http://localhost:9000/v1" {
		t.Fatal("lost original endpoint")
	}
}
