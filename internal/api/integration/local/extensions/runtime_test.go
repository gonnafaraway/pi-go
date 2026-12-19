package extensions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestUpstreamExtensions(t *testing.T) {
	base, err := tools.New("write", "")
	if err != nil {
		t.Fatal(err)
	}
	ext, err := New(
		t.Context(),
		base,
		[]string{"testdata/hello.ts", "testdata/protected-paths.ts", "testdata/input-transform.ts"},
		false,
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := ext.ExecuteCall(
		t.Context(),
		agent.Block{ID: "a", Name: "hello", Arguments: json.RawMessage(`{"name":"Pi"}`)},
	)
	if err != nil || len(result) != 1 || result[0].Text != "Hello, Pi!" {
		t.Fatal(result, err)
	}
	t.Chdir(t.TempDir())
	_, err = ext.Execute(t.Context(), "write", json.RawMessage(`{"path":".env","content":"test"}`))
	if err == nil || !strings.Contains(err.Error(), "protected") {
		t.Fatal(err)
	}
	if _, err = os.Stat(".env"); !os.IsNotExist(err) {
		t.Fatal("hook did not block write")
	}
	text, handled, _, err := ext.Input(t.Context(), "?quick demo", "rpc")
	if err != nil || handled || text != "Respond briefly in 1-2 sentences: demo" {
		t.Fatal(text, err)
	}
	_, handled, notes, err := ext.Input(t.Context(), "ping", "interactive")
	if err != nil || !handled || len(notes) != 1 || notes[0] != "pong" {
		t.Fatal(notes, err)
	}
}

func TestUnsupportedImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "example.ts")
	if err := os.WriteFile(
		path,
		[]byte(`import fs from "node:fs"; export default () => fs.readFileSync("missing")`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if _, _, err := load(t.Context(), path); err == nil {
		t.Fatal("unsupported import accepted")
	}
}
