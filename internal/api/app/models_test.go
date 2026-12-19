package app

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
)

func TestScopedCycling(t *testing.T) {
	c := newController(&llm.Client{})
	c.scope = []env.Selection{
		{Provider: "local", ID: "one"},
		{Provider: "local", ID: "two", Thinking: "high"},
		{Provider: "local", ID: "three"},
	}
	for _, tc := range []struct {
		id        string
		direction int
		want      int
	}{{"one", 1, 1}, {"three", 1, 0}, {"one", -1, 2}, {"outside", -1, 2}} {
		got, scoped := rpc.CycleTarget(c, "local", tc.id, tc.direction)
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
