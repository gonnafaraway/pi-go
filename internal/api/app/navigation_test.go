package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRPCSessionNavigationHooks(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, "navigate.ts")
	code := `export default pi=>{
  let path, target, attempts=0;
  pi.on("session_start",(e,ctx)=>{
    const current=ctx.sessionManager.getSessionFile();
    if(e.reason==="startup") {
      path=current;
      pi.appendEntry("anchor",{});
    } else if(e.reason==="new"&&current===target&&path===e.previousSessionFile&&path!==current) {
      ctx.ui.notify("bound new journal");
    }
  });
  pi.on("session_before_switch",()=>{throw Error("broken handler")});
  pi.on("session_before_switch",async(e,ctx)=>{
    if (ctx.sessionManager.getSessionFile()!==path) throw Error("changed early");
    if (e.reason==="resume") return {cancel:e.targetSessionFile==="missing.jsonl"};
    if (e.reason==="new"&&!e.targetSessionFile) return {cancel:++attempts===1};
  });
  pi.on("session_before_switch",(_,ctx)=>ctx.ui.notify("permitted"));
  pi.on("session_before_fork",(e,ctx)=>{
    if(e.position==="at")return {cancel:e.entryId===ctx.sessionManager.getLeafId()};
    return {cancel:e.position==="before"&&e.entryId==="abc"};
  });
  pi.on("session_shutdown",(e,ctx)=>{
    if(e.reason==="new"&&ctx.sessionManager.getSessionFile()===path)target=e.targetSessionFile;
    ctx.ui.notify("shutdown "+e.reason);
  });
}`
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := os.CreateTemp(dir, "input")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	requests := `{"type":"new_session"}
{"type":"switch_session","sessionPath":"missing.jsonl"}
{"type":"fork","entryId":"abc"}
{"type":"clone"}
{"type":"new_session"}
`
	if _, err = input.WriteString(requests); err != nil {
		t.Fatal(err)
	}
	if _, err = input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	args := []string{
		"--agent-dir",
		dir,
		"--session-dir",
		dir,
		"--mode",
		"rpc",
		"--offline",
		"--no-mcp",
		"--provider",
		"ollama",
		"-e",
		file,
	}
	var out, notes bytes.Buffer
	if err = Run(t.Context(), args, input, &out, &notes); err != nil {
		t.Fatal(err, notes.String())
	}
	dec := json.NewDecoder(&out)
	for i := range 5 {
		var reply struct {
			Success bool
			Data    struct{ Cancelled *bool }
		}
		if err = dec.Decode(
			&reply,
		); err != nil || !reply.Success || reply.Data.Cancelled == nil ||
			*reply.Data.Cancelled != (i < 4) {
			t.Fatalf("reply %d: %+v, %v, %s, %s", i, reply, err, out.String(), notes.String())
		}
	}
	for _, marker := range []string{"permitted", "shutdown new", "bound new journal", "shutdown quit"} {
		if strings.Count(notes.String(), marker) != 1 {
			t.Fatal(notes.String())
		}
	}
	if strings.Count(notes.String(), "broken handler") != 3 {
		t.Fatal(notes.String())
	}
}
