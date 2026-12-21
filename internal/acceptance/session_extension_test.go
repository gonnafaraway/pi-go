package acceptance_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

func TestExtensionPersistsSessionStateAcrossRuns(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, "remember.ts")
	path := filepath.Join(dir, "chat.jsonl")
	code := `export default pi=>{
  let count;
  pi.on("session_start",(_,ctx)=>{
   const m=ctx.sessionManager;
   if(!m.getSessionId()||m.getSessionId()!==m.getHeader().id||!m.getSessionFile())throw Error("missing session");
   count=m.getBranch().filter(e=>e.type==="custom"&&e.customType==="counter").length;
  });
  pi.registerCommand("count",{handler(_,ctx){
    if(typeof count!=="number")throw Error("startup not bound");
    const m=ctx.sessionManager;
    pi.appendEntry("counter",{value:count+1});
    const id=m.getLeafId();
    if(m.getLeafEntry().data.value!==count+1||m.getEntry(id).customType!=="counter")throw Error("invalid state");
    pi.setLabel(id,"bookmark");
    pi.setSessionName("work");
    if(m.getLabel(id)!=="bookmark"||pi.getSessionName()!=="work"||m.getSessionName()!=="work")throw Error("metadata");
    const rows=m.getEntries();
    rows[0].customType="mutated";
    if(m.getEntries()[0].customType==="mutated")throw Error("shared mutable state");
    ctx.ui.notify("count="+(count+1));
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
	for _, want := range []string{"count=1", "count=2"} {
		var out, stderr bytes.Buffer
		args := []string{
			"--agent-dir",
			dir,
			"--session",
			path,
			"--provider",
			"ollama",
			"--no-mcp",
			"--no-approve",
			"-e",
			file,
			"-p",
			"/count",
		}
		if err = app.Run(t.Context(), args, input, &out, &stderr); err != nil || !strings.Contains(out.String(), want) {
			t.Fatal(err, out.String(), stderr.String())
		}
	}
	log, err := session.Load(path)
	if err != nil || log.Name != "work" || len(log.Labels()) != 2 || len(log.History()) != 0 {
		t.Fatal("extension metadata reached model history", err)
	}
}
