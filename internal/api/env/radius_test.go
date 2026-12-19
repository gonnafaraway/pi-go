package env

import (
	"io"
	"testing"
)

func TestRadiusPreset(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "test-radius")
	for _, key := range []string{"PI_MODEL", "PI_API", "PI_API_KEY", "PI_BASE_URL"} {
		t.Setenv(key, "")
	}
	args := []string{"--agent-dir", t.TempDir(), "--no-approve", "--provider", "radius"}
	opts, err := Parse(args, io.Discard)
	if err != nil || opts.API != "pi-messages" || opts.Key != "test-radius" || opts.Model != "deepseek-v4.1-flash" {
		t.Fatal("failed to resolve Radius", err)
	}
	custom, err := Parse(append(args, "--base-url", "https://example.invalid"), io.Discard)
	if err != nil || custom.Key != "" || custom.Token != nil {
		t.Fatal("credential crossed endpoint", err)
	}
}
