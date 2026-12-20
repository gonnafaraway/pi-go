package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateTargets(t *testing.T) {
	t.Setenv("PI_OFFLINE", "")
	for _, args := range [][]string{{"--release", "--offline"}, {"--local", "--release"}, {"--release", "--self"}, {"--models", "--all"}, {"--self", "--models"}, {"--extension"}, {"--local", "--all"}, {"--models", "--offline"}, {"--extensions", "--force"}, {"--extension", "--self"}} {
		if _, err := parseUpdates(args); err == nil {
			t.Error("accepted", args)
		}
	}
	for arg, target := range map[string]string{"": "self", "pi": "self", "--self": "self", "--release": "release", "--release --force": "release", "--models": "models", "--all": "all", "--extensions": "extensions", "--extension test": "extensions"} {
		o, err := parseUpdates(strings.Fields(arg))
		if err != nil || o.target != target {
			t.Fatal(o, err)
		}
	}
}

func TestUpdateReleaseCompanions(t *testing.T) {
	o, err := parseUpdates([]string{"--release", "--with-tools"})
	if err != nil || !o.withTools || o.target != "release" {
		t.Fatal(o, err)
	}
	for _, args := range [][]string{{"--with-tools"}, {"--self", "--with-tools"}, {"--release", "--with-tools", "--offline"}} {
		if _, err := parseUpdates(args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestUpdateExtensionAlias(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"packages":["./local"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "local"), 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	args := []string{"--agent-dir", dir, "update", "--extension", "./local", "--offline"}
	if err := Run(
		t.Context(),
		args,
		nil,
		&out,
		io.Discard,
	); err != nil ||
		!strings.Contains(out.String(), "Updated ./local") {
		t.Fatal(out.String(), err)
	}
}
