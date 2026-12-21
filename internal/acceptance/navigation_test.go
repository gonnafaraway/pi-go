package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/app"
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
	if err = app.Run(t.Context(), args, input, &out, &notes); err != nil {
		t.Fatal(err, notes.String())
	}
	dec := json.NewDecoder(&out)
	var notifications []string
	for i := 0; i < 5; {
		var reply struct {
			Type, Method, Message string
			Success               bool
			Data                  struct{ Cancelled *bool }
		}
		if err = dec.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if reply.Type == "extension_ui_request" && reply.Method == "notify" {
			notifications = append(notifications, reply.Message)
			continue
		}
		if !reply.Success || reply.Data.Cancelled == nil || *reply.Data.Cancelled != (i < 4) {
			t.Fatalf("reply %d: %+v, %s", i, reply, notes.String())
		}
		i++
	}
	if strings.Join(notifications, "/") != "permitted/shutdown new/bound new journal" ||
		strings.Count(notes.String(), "shutdown quit") != 1 {
		t.Fatal(notifications, notes.String())
	}
	if strings.Count(notes.String(), "broken handler") != 3 {
		t.Fatal(notes.String())
	}
}

func TestRPCNavigationDialogs(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, "dialogs.ts")
	code := `export default pi=>{
  pi.on("session_start",async(e,ctx)=>{
    if(e.reason==="startup"){
      const name=await ctx.ui.input("Session name","",{timeout:3000});
      if(name)pi.setSessionName(name);
    }else{
      ctx.ui.notify("opened "+e.reason);
    }
  });
  pi.on("session_before_switch",async(_,ctx)=>({cancel:!await ctx.ui.confirm("Switch?","New chat")}));
  pi.on("session_before_fork",async(_,ctx)=>({cancel:!await ctx.ui.select("Fork?",["yes"],{timeout:30})}));
 }`
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	in, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = w.Close() }()
	r, out := io.Pipe()
	defer func() { _ = r.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = w.Close(); _ = r.Close() })
	defer stop()
	done := make(chan error, 1)
	go func() {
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
		runErr := app.Run(ctx, args, in, out, io.Discard)
		_ = out.CloseWithError(runErr)
		done <- runErr
	}()
	enc := json.NewEncoder(w)
	dec := json.NewDecoder(r)
	type msg = map[string]any
	send := func(m msg) {
		t.Helper()
		if err := enc.Encode(m); err != nil {
			t.Fatal(err)
		}
	}
	read := func(kind, method string) msg {
		t.Helper()
		var m msg
		for {
			m = nil
			if err := dec.Decode(&m); err != nil {
				t.Fatal(err)
			}
			if m["type"] == "session_info_changed" || m["type"] == "session_changed" {
				continue
			}
			if m["type"] != kind || method != "" && m["method"] != method {
				t.Fatalf("want %s/%s got %v", kind, method, m)
			}
			return m
		}
	}
	response := func(id string) msg {
		t.Helper()
		m := read("response", "")
		if m["id"] != id || m["success"] != true {
			t.Fatal(m)
		}
		return m["data"].(msg)
	}
	dialog := read("extension_ui_request", "input")
	send(msg{"id": "state", "type": "get_state"})
	send(msg{"type": "extension_ui_response", "id": "wrong", "value": "ignore"})
	send(msg{"type": "extension_ui_response", "id": dialog["id"], "value": "команда"})
	initial := response("state")
	if initial["sessionName"] != "команда" {
		t.Fatal(initial)
	}
	send(msg{"id": "no", "type": "new_session"})
	dialog = read("extension_ui_request", "confirm")
	send(msg{"id": "queued", "type": "get_state"})
	send(msg{"type": "extension_ui_response", "id": dialog["id"], "cancelled": true})
	if response("no")["cancelled"] != true || response("queued")["sessionId"] != initial["sessionId"] {
		t.Fatal("cancelled switch changed journal")
	}
	send(msg{"id": "fork", "type": "clone"})
	late := read("extension_ui_request", "select")
	if response("fork")["cancelled"] != true {
		t.Fatal("timed out fork")
	}
	send(msg{"type": "extension_ui_response", "id": late["id"], "value": "yes"})
	send(msg{"id": "yes", "type": "new_session"})
	dialog = read("extension_ui_request", "confirm")
	send(msg{"type": "extension_ui_response", "id": dialog["id"], "confirmed": true})
	if note := read("extension_ui_request", "notify"); note["message"] != "opened new" {
		t.Fatal(note)
	}
	if response("yes")["cancelled"] != false {
		t.Fatal("confirmed switch rejected")
	}
	send(msg{"id": "eof", "type": "new_session"})
	read("extension_ui_request", "confirm")
	_ = w.Close()
	if response("eof")["cancelled"] != true {
		t.Fatal("closed input must cancel dialog")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
