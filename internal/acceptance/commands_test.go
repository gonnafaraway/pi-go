package acceptance_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
)

func TestExtensionCommandWithoutModel(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, "command.ts")
	code := `export default function(pi){
 let started=false;
 pi.on("session_start",e=>{started=e.reason==="startup"});
 pi.on("session_shutdown",(_,ctx)=>ctx.ui.notify("closed"));
 pi.on("agent_end",(_,ctx)=>ctx.ui.notify("finished"));
 pi.on("agent_settled",(e,ctx)=>{if(e.aborted===false)ctx.ui.notify("settled")});
 pi.registerCommand("demo",{description:"demo command",async handler(args,ctx){
 if(!started)throw Error("extension not ready");
 ctx.ui.notify("args="+args);
 }});
 }`
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := os.CreateTemp(dir, "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	var out, stderr bytes.Buffer
	err = app.Run(
		t.Context(),
		[]string{"--agent-dir", dir, "--no-session", "--provider", "ollama", "-e", file, "-p", "/demo test value"},
		input,
		&out,
		&stderr,
	)
	if err != nil || !strings.Contains(out.String(), "args=test value") ||
		!strings.Contains(out.String(), "finished") || !strings.Contains(out.String(), "settled") ||
		!strings.Contains(stderr.String(), "closed") {
		t.Fatal(err, out.String(), stderr.String())
	}
}
