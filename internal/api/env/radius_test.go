package env

import (
	"io"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

func TestRadiusCredentialsStayWithIssuer(t *testing.T) {
	dir := t.TempDir()
	store := oauth.Store{Dir: dir}
	for _, cred := range []oauth.Credential{
		{Type: "api_key", Key: "key"},
		{Type: "oauth", Access: "first", Refresh: "second", Gateway: "https://one.invalid", Expires: time.Now().Add(time.Hour).UnixMilli()},
	} {
		t.Setenv("PI_RADIUS_GATEWAY", "https://one.invalid")
		if err := store.Save(t.Context(), "radius", cred); err != nil {
			t.Fatal(err)
		}
		registry, err := LoadRegistry(dir)
		if err != nil {
			t.Fatal(err)
		}
		endpoint, err := registry.Resolve("radius", "", "")
		if err != nil || endpoint.URL != "https://one.invalid/v1" || endpoint.Key != cred.Key {
			t.Fatal("wrong endpoint", err)
		}
		t.Setenv("PI_RADIUS_GATEWAY", "https://two.invalid")
		if _, err := registry.Resolve("radius", "", ""); err == nil {
			t.Fatal("reused old credential")
		}
		if cred.Type == "oauth" {
			if endpoint.Token == nil {
				t.Fatal("missing OAuth callback")
			}
			if token, err := endpoint.Token(t.Context()); err != nil || token != "first" {
				t.Fatal("issuer changed after confirmation", err)
			}
		}
	}
}

func TestRadiusPreset(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "test-radius")
	for _, key := range []string{"PI_MODEL", "PI_API", "PI_API_KEY", "PI_BASE_URL", "PI_RADIUS_GATEWAY"} {
		t.Setenv(key, "")
	}
	args := []string{"--agent-dir", t.TempDir(), "--no-approve", "--provider", "radius"}
	opts, err := Parse(args, io.Discard)
	if err != nil || opts.API != "pi-messages" || opts.Key != "test-radius" || opts.Model != "deepseek-v4.1-flash" {
		t.Fatal("failed to resolve Radius", err)
	}
	t.Setenv("PI_RADIUS_GATEWAY", "test.example.invalid")
	gateway, err := Parse(args, io.Discard)
	if err != nil || gateway.BaseURL != "https://test.example.invalid/v1" || gateway.Key != "test-radius" {
		t.Fatal("wrong Radius gateway", err)
	}
	custom, err := Parse(append(args, "--base-url", "https://example.invalid"), io.Discard)
	if err != nil || custom.Key != "" || custom.Token != nil {
		t.Fatal("credential crossed endpoint", err)
	}
}
