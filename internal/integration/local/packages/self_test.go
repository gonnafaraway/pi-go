package packages

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSelfUpdateHelper(t *testing.T) {
	if os.Getenv("PI_TEST_UPDATE_CHILD") != "yes" {
		return
	}
	if !slices.Equal(os.Args[len(os.Args)-2:], []string{commandName, "one argument with spaces"}) {
		t.Fatal("configured arguments changed")
	}
	cwd, err := os.Getwd()
	if err != nil || cwd != os.Getenv("PI_TEST_UPDATE_HOME") {
		t.Fatal("updater started in project folder", err)
	}
	t.Log("test updater ran")
}

func TestSelfUpdateConfiguration(t *testing.T) {
	t.Setenv("PI_SELF_UPDATE_COMMAND", "")
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	if err := os.Mkdir(".pi", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".pi/settings.json", []byte(`{"selfUpdateCommand":["project"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if args, err := updateArgs(dir); err != nil || len(args) > 0 {
		t.Fatal("project configuration took effect", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_TEST_UPDATE_HOME", home)
	t.Setenv("PI_TEST_UPDATE_CHILD", "yes")
	cmd := []string{
		exe,
		"-test.run=^TestSelfUpdateHelper$",
		"-test.v",
		"--",
		"{packageName}",
		"one argument with spaces",
	}
	data, err := json.Marshal(map[string]any{"selfUpdateCommand": cmd})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "settings.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = UpdateSelf(
		t.Context(),
		dir,
		false,
		&out,
		io.Discard,
	); err != nil ||
		!strings.Contains(out.String(), "test updater ran") {
		t.Fatal(out.String(), err)
	}
	t.Setenv("PI_SELF_UPDATE_COMMAND", " go  install {installSpec} ")
	args, err := updateArgs(dir)
	if err != nil || !slices.Equal(installArgs(args, "v1.2.3"), []string{"go", "install", commandName + "@v1.2.3"}) {
		t.Fatal(args, err)
	}
}
