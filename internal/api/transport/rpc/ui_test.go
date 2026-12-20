package rpc

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

const rpcPlugin = `export default function(pi) {
 pi.registerCommand("dialog",{handler: async (args,ctx)=>{
  if (!ctx.hasUI) throw Error("missing user interface");
  const {ui}=ctx;
  ui.setStatus("task","waiting");
  const answer=await ui.confirm("Proceed?",args,{timeout:3000});
  if (!answer) return ui.notify("cancelled","warning");
  const pick=await ui.select("Choice",["one","two"]);
  const text=await ui.input("Name","user");
  const body=await ui.editor("Edit",text);
  ui.setWidget("details",[pick],{placement:"belowEditor"});
  ui.setTitle("Done");
  ui.setEditorText(body);
  ui.notify([pick,text,body].join(" / "));
 }});
 pi.registerCommand("timeout",{handler: async (_,ctx)=>{
  const reply=await ctx.ui.input("Question","",{timeout:20});
  ctx.ui.notify(reply===undefined ? "expired" : "unexpected");
 }});
}`

type rpcPeer struct {
	in   *io.PipeWriter
	out  *json.Decoder
	done chan error
}

func newUIPeer(t *testing.T) *rpcPeer {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	path := filepath.Join(t.TempDir(), "plugin.ts")
	if err := os.WriteFile(path, []byte(rpcPlugin), 0o600); err != nil {
		t.Fatal(err)
	}
	base := fixture{}
	set, err := extensions.New(ctx, base, []string{path}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	in, w := io.Pipe()
	r, out := io.Pipe()
	p := &rpcPeer{w, json.NewDecoder(r), make(chan error, 1)}
	t.Cleanup(func() { _ = w.Close(); _ = r.Close() })
	context.AfterFunc(ctx, func() { _ = in.Close(); _ = out.Close() })
	go func() {
		err := Serve(ctx, in, out, chat.New(base, set, base, nil), State{})
		_ = out.CloseWithError(err)
		p.done <- err
	}()
	return p
}

func (p *rpcPeer) send(t *testing.T, msg object) {
	t.Helper()
	if err := json.NewEncoder(p.in).Encode(msg); err != nil {
		t.Fatal(err)
	}
}

func (p *rpcPeer) next(t *testing.T, method string) object {
	t.Helper()
	for {
		var event object
		if err := p.out.Decode(&event); err != nil {
			t.Fatal(method, err)
		}
		switch event["type"] {
		case "response":
			if event["success"] != true || event["command"] == "extension_ui_response" {
				t.Fatal(event)
			}
		case "error":
			t.Fatal(event)
		case "agent_settled", "extension_ui_request":
			if event["method"] != method && (method != "settled" || event["type"] != "agent_settled") {
				t.Fatalf("expected %s, got %v", method, event)
			}
			return event
		}
	}
}

func TestExtensionUIDialog(t *testing.T) {
	p := newUIPeer(t)
	p.send(t, object{"type": "prompt", "message": "/dialog Привет"})
	if got := p.next(t, "setStatus"); got["statusText"] != "waiting" {
		t.Fatal(got)
	}
	q := p.next(t, "confirm")
	if q["message"] != "Привет" || q["timeout"] != float64(3000) {
		t.Fatal(q)
	}
	p.send(t, object{"type": "extension_ui_response", "id": "wrong", "confirmed": false})
	p.send(t, object{"type": "extension_ui_response", "id": q["id"], "confirmed": true})
	for _, tc := range []struct{ method, value string }{{"select", "two"}, {"input", "мир"}, {"editor", "draft"}} {
		q = p.next(t, tc.method)
		if tc.method == "editor" && q["prefill"] != "мир" {
			t.Fatal(q)
		}
		p.send(t, object{"type": "extension_ui_response", "id": q["id"], "value": tc.value})
	}
	if v := p.next(t, "setWidget"); v["widgetPlacement"] != "belowEditor" {
		t.Fatal(v)
	}
	p.next(t, "setTitle")
	p.next(t, "set_editor_text")
	if v := p.next(t, "notify"); v["message"] != "two / мир / draft" {
		t.Fatal(v)
	}
	p.next(t, "settled")
	p.send(t, object{"type": "prompt", "message": "/timeout"})
	p.next(t, "input")
	if v := p.next(t, "notify"); v["message"] != "expired" {
		t.Fatal(v)
	}
	p.next(t, "settled")
	_ = p.in.Close()
	if err := <-p.done; err != nil {
		t.Fatal(err)
	}
}

func TestExtensionUIDismiss(t *testing.T) {
	for _, action := range []string{"cancelled", "abort", "EOF"} {
		t.Run(action, func(t *testing.T) {
			p := newUIPeer(t)
			p.send(t, object{"type": "prompt", "message": "/dialog"})
			p.next(t, "setStatus")
			q := p.next(t, "confirm")
			switch action {
			case "cancelled":
				p.send(t, object{"type": "extension_ui_response", "id": q["id"], "cancelled": true})
			case "abort":
				p.send(t, object{"type": "abort"})
			case "EOF":
				_ = p.in.Close()
			}
			if action != "abort" {
				if v := p.next(t, "notify"); v["message"] != "cancelled" || v["notifyType"] != "warning" {
					t.Fatal(v)
				}
			}
			if v := p.next(t, "settled"); action == "abort" && v["aborted"] != true {
				t.Fatal(v)
			}
			_ = p.in.Close()
			if err := <-p.done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
