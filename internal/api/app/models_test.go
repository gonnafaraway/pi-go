package app

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestCustomModelsOverrideCatalogOnce(t *testing.T) {
	client := &llm.Client{Provider: "openai", Model: "gpt-6.2-sol", API: "openai-responses"}
	c := newController(client)
	c.registry.Custom = map[string]env.CustomProvider{
		"openai": {Models: []catalog.Model{
			{ID: client.Model, Name: "chosen"},
			{
				ID:      "gpt-4o",
				Name:    "override",
				API:     "openai-completions",
				Headers: map[string]string{"X-Private": "secret"},
			},
			{ID: "gpt-4o", Name: "duplicate"},
			{ID: "non-chat", Type: "image"},
		}},
	}
	models := c.Available()
	if models[0].Name != "chosen" {
		t.Fatal(models[0].Name)
	}
	var matches int
	for _, m := range models {
		if m.Provider != "openai" {
			continue
		}
		if m.ID == "non-chat" {
			t.Fatal("image model exposed as chat")
		}
		if m.ID == "gpt-4o" {
			matches++
			if m.Name != "override" || len(m.Headers) != 0 {
				t.Fatal("incorrect custom metadata")
			}
		}
	}
	if matches != 1 {
		t.Fatalf("got %d entries for the same provider and model", matches)
	}
	m, err := c.Select("openai", "gpt-4o")
	if err != nil || m.Name != "override" || m.API != "openai-completions" || m.API != client.API ||
		len(m.Headers) != 0 {
		t.Fatal(err, m.Name, m.API)
	}
	c.fixedEndpoint = true
	if _, err := c.Select("openai", "gpt-4o"); err != nil || client.API != "openai-responses" {
		t.Fatal(err, client.API)
	}
}

func TestScopedCycling(t *testing.T) {
	c := newController(&llm.Client{})
	c.scope = []catalog.Selection{
		{Provider: "local", ID: "one"},
		{Provider: "local", ID: "two", Thinking: "high"},
		{Provider: "local", ID: "three"},
	}
	for _, tc := range []struct {
		id        string
		direction int
		want      int
	}{{"one", 1, 1}, {"three", 1, 0}, {"one", -1, 2}, {"outside", -1, 2}} {
		got, scoped := chat.CycleTarget(c, "local", tc.id, tc.direction)
		if !scoped || got != c.scope[tc.want] {
			t.Fatal(tc, got)
		}
	}
}

func TestSwitchProviderCredentials(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "test-anthropic")
	t.Setenv("OPENAI_API_KEY", "")
	client := llm.Client{Provider: "local", Key: "test-local", BaseURL: "http://localhost:9000/v1", Model: "demo"}
	control := newController(&client)
	if _, err := control.Select(
		"anthropic",
		"test",
	); err != nil || client.Key != "test-anthropic" ||
		client.API != "anthropic-messages" {
		t.Fatal("wrong credential or protocol")
	}
	if _, err := control.Select("openai", "test"); err == nil || client.Provider != "anthropic" {
		t.Fatal("unconfigured switch changed model")
	}
	if _, err := control.Select(
		"local",
		"new",
	); err != nil || client.Key != "test-local" ||
		client.BaseURL != "http://localhost:9000/v1" {
		t.Fatal("lost original endpoint")
	}
}
