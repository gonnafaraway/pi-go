package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestReloadKeepsConversation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	o, err := env.Parse(
		[]string{"--provider", "ollama", "--agent-dir", dir, "--no-approve", "--no-context-files"},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	r := &sessionRuntime{ctx: t.Context(), base: o, stderr: io.Discard}
	if err = r.load(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer r.close()
	model := new(llm.Client)
	history := []agent.Message{{Role: "user", Content: agent.Text("remember me")}}
	c := chat.New(model, r.current.active, new(session.Log), history)
	r.bind(c, newController(model))
	folder := filepath.Join(dir, "extensions")
	if err = os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	save := func(code string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, "demo.ts"), []byte(code), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(want string) {
		t.Helper()
		var output strings.Builder
		if err := c.Prompt(t.Context(), "/demo", func(e agent.Event) {
			if e.Type == "extension_notify" {
				output.WriteString(e.Delta)
			}
		}); err != nil {
			t.Fatal(err)
		}
		if output.String() != want || len(c.History()) != 1 || session.Text(c.History()[0]) != "remember me" {
			t.Fatal(output.String(), c.History())
		}
	}
	code := `export default pi=>pi.registerCommand("demo",{handler(_,ctx){ctx.ui.notify("first")}})`
	save(code)
	if err = c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	run("first")
	save("export default (")
	if err = c.Reload(t.Context()); err == nil {
		t.Fatal("broken extension accepted")
	}
	run("first")
	save(strings.ReplaceAll(code, "first", "second"))
	if err = c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	run("second")
	if err = os.WriteFile(filepath.Join(dir, "mcp.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = c.Reload(t.Context()); err == nil {
		t.Fatal("broken server configuration ignored")
	}
	run("second")
}
