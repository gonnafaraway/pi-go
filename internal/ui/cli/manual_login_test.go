package cli

import (
	"io"
	"testing"
)

func TestManualCodeOptions(t *testing.T) {
	for _, provider := range []string{"openrouter", "anthropic"} {
		o, err := parseAuthOptions("login", []string{provider, "--manual-code", "--no-browser"}, io.Discard)
		if err != nil || !o.manualCode || !o.noBrowser {
			t.Fatal("manual code flags", err)
		}
	}
	for _, args := range [][]string{{"kimi-coding", "--manual-code"}, {"anthropic", "--manual-code", "--api-key"}} {
		if _, err := parseAuthOptions("login", args, io.Discard); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
