package app

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

func TestSessionAccountChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENAI_API_KEY", "")
	store := oauth.Store{Dir: dir}
	preset := env.Providers()["openai"]
	client := llm.Client{Provider: "openai", Model: preset.Model, BaseURL: preset.URL, Token: loginRequired}
	control := newController(&client)
	control.agentDir = dir
	if names, err := control.AccountProviders(false); err != nil || !slices.Contains(names, "openai") {
		t.Fatal(names, err)
	}
	if err := store.Save(t.Context(), "openai", oauth.Credential{Type: "api_key", Key: "stored-fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := control.reloadAccount("openai"); err != nil || client.Key != "stored-fixture" || client.Token != nil {
		t.Fatal("login did not reach active client", err)
	}
	if names, err := control.AccountProviders(true); err != nil || !slices.Equal(names, []string{"openai"}) {
		t.Fatal(names, err)
	}
	if err := control.ChangeAccount(t.Context(), "openai", true, false, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := control.Select("openai", "another"); err != nil {
		t.Fatal(err)
	}
	if client.Key != "" || client.Token == nil {
		t.Fatal("logged-out account reused")
	}
	if _, err := client.Token(t.Context()); err == nil || !strings.Contains(err.Error(), "/login") {
		t.Fatal("missing sign-in guidance", err)
	}
	if names, err := control.AccountProviders(true); err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
}

func TestAccountChangeHonorsExplicitEndpoint(t *testing.T) {
	client := llm.Client{Provider: "openai", Model: "fixture", BaseURL: "https://other.invalid", Key: "custom-fixture"}
	control := newController(&client)
	control.agentDir = t.TempDir()
	control.explicitAccess = true
	t.Setenv("OPENAI_API_KEY", "environment-fixture")
	if err := control.reloadAccount("openai"); err != nil || client.Key != "custom-fixture" {
		t.Fatal("stored account leaked to explicit endpoint", err)
	}
	control.explicitAccess = false
	if err := control.reloadAccount("openai"); err == nil || client.Key != "" || client.Token == nil {
		t.Fatal("unexpected endpoint accepted", err)
	}
}
