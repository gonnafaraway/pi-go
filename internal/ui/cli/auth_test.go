package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
)

func TestAccountCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("OPENROUTER_API_KEY", "")
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(
		path,
		[]byte(`{"openrouter":{"type":"oauth","access":"sample-secret","expires":9007199254740991}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	command := func(args ...string) error {
		out.Reset()
		return runCommand(t.Context(), append([]string{"auth"}, args...), &out, io.Discard)
	}
	if err := command(
		"check",
		"--provider",
		"openrouter",
		"--json",
	); err != nil || !strings.Contains(out.String(), "ready") ||
		strings.Contains(out.String(), "sample-secret") {
		t.Fatal("unexpected auth status", err)
	}
	o, err := config.Parse([]string{"--provider", "openrouter", "--base-url", "https://example.invalid"}, io.Discard)
	if err != nil || o.Token != nil {
		t.Fatal("account leaked to custom base URL")
	}
	for range 2 {
		if err := command("logout", "openrouter"); err != nil {
			t.Fatal(err)
		}
	}
	var status *AuthStatusError
	if !errors.As(command("check", "openrouter"), &status) || status.Code != 1 {
		t.Fatal("expected not_ready")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !errors.As(command("check", "openrouter"), &status) || status.Code != 2 {
		t.Fatal("expected invalid")
	}
}
