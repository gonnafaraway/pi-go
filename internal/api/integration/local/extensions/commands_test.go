package extensions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestCommandMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "example.js")
	if err := os.WriteFile(
		path,
		[]byte(`export default pi=>pi.registerCommand("check",{description:"Check files",handler(){}})`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	base, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	set, err := New(t.Context(), base, []string{path}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	defs := set.Commands()
	if len(defs) != 1 || defs[0].Name != "check" || defs[0].Source != "extension" ||
		defs[0].Description != "Check files" ||
		defs[0].SourceInfo.Path != path {
		t.Fatal(defs)
	}
	if _, err = New(t.Context(), base, []string{path, path}, false, ""); err == nil {
		t.Fatal("duplicate command accepted")
	}
}
