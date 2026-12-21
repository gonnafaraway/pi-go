package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestScopeRejectsForwardedKey(t *testing.T) {
	t.Setenv("PI_PROVIDER", "")
	t.Setenv("PI_MODEL", "")
	t.Setenv("ANTHROPIC_API_KEY", "test")
	_, err := Parse(
		[]string{
			"--agent-dir",
			t.TempDir(),
			"--provider",
			"openai",
			"--api-key",
			"test-only",
			"--models",
			"anthropic/*",
		},
		io.Discard,
	)
	if err == nil {
		t.Fatal("scope forwarded a key to another provider")
	}
}

func TestScope(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_PROVIDER", "")
	t.Setenv("PI_MODEL", "")
	if err := os.WriteFile(
		filepath.Join(dir, "models.json"),
		[]byte(
			`{"providers":{"demo":{"baseUrl":"http://localhost:9000/v1","models":[{"id":"my-one"},{"id":"my-two"},{"id":"team/fast"}]}}}`,
		),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	o, err := Parse([]string{"--agent-dir", dir, "--models", "DEMO/MY-*:low,demo/my-one,team/fast:high"}, io.Discard)
	if err != nil || len(o.Scope) != 3 || o.Model != "my-one" || o.Thinking != "low" || o.Scope[2].Thinking != "high" {
		t.Fatal(o.Model, o.Scope, err)
	}
	o, err = Parse(
		[]string{"--agent-dir", dir, "--model", "demo/my-two:high", "--thinking", "off", "--models", "myone"},
		io.Discard,
	)
	if err != nil || o.Model != "my-two" || o.Thinking != "off" || len(o.Scope) != 1 {
		t.Fatal(o.Model, o.Thinking, err)
	}
}
