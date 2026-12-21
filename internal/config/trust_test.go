package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTrustInheritance(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	child := filepath.Join(root, "project")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(child)
	command := func(action string) string {
		t.Helper()
		result, err := TrustCommand(t.Context(), dir, action)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	check := func(expected bool) {
		t.Helper()
		got, err := ProjectTrusted(dir)
		if err != nil || got != expected {
			t.Fatal(expected, got, err)
		}
	}
	if !strings.Contains(command(""), "No saved") {
		t.Fatal("unexpected saved decision")
	}
	check(false)
	command("deny")
	command("parent")
	check(true)
	command("deny")
	check(false)
	if approved, err := (Options{AgentDir: dir, Approve: true}).trusted("", nil); !approved || err != nil {
		t.Fatal(approved, err)
	}
	check(false)
	command("clear")
	check(true)
	t.Chdir(root)
	command("clear")
	check(false)
	command("allow")
	t.Chdir(child)
	check(true)
	if runtime.GOOS == "windows" && !sameFolder(root, strings.ToUpper(root)) {
		t.Fatal("case sensitive Windows lookup")
	}
}

func TestMalformedTrust(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trust.json")
	for _, bad := range []string{"null", "[", `{"path":"yes"}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := TrustCommand(t.Context(), dir, "allow"); err == nil {
			t.Fatal("malformed file overwritten")
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != bad {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte("\ufeff{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := TrustCommand(t.Context(), dir, ""); err != nil {
		t.Fatal(err)
	}
}
