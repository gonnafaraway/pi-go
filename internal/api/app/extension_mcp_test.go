package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func writeMCPFixture(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtensionMCPRegistration(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	var first, second, turns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			var body struct {
				Tools []struct{ Function struct{ Name string } }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			for _, tool := range body.Tools {
				if strings.HasPrefix(tool.Function.Name, "mcp__") {
					t.Errorf("tool after removal: %s", tool.Function.Name)
				}
			}
			turns.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"done"}}]}`+"\n\ndata: [DONE]")
			return
		}
		var req struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "initialize":
			switch r.URL.Path {
			case "/first":
				first.Add(1)
			case "/second":
				second.Add(1)
			default:
				t.Errorf("unexpected connection to %s", r.URL.Path)
			}
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`,
				req.ID,
			)
		case "tools/list":
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"read","inputSchema":{"type":"object"}}]}}`,
				req.ID,
			)
		default:
			t.Error(req.Method)
		}
	}))
	defer srv.Close()
	path := writeMCPFixture(t, filepath.Join(dir, "extension.ts"), fmt.Sprintf(`
 export default pi=>{
  const base=%q;
  pi.registerMcpServer("local-docs",{url:base+"/first",exposure:"direct"});
  pi.registerMcpServer("file_docs",{url:base+"/masked"});
  const copy=pi.getMcpServers();
  copy[0].config.url="bad";
  if(pi.getMcpServers()[0].config.url!==base+"/first")throw Error("mutable registry");
  pi.on("session_start",()=>pi.registerMcpServer("local-docs",{url:base+"/second",exposure:"direct"}));
  pi.on("turn_start",()=>pi.unregisterMcpServer("local-docs"));
 }`, srv.URL))
	config := fmt.Sprintf(`{"mcpServers":{"file-docs":{"url":"%s/disabled","enabled":false}}}`, srv.URL)
	cfgPath := writeMCPFixture(t, filepath.Join(dir, "mcp.json"), config)
	args := []string{"--provider", "ollama", "--agent-dir", dir, "--no-approve", "--no-context-files", "-e", path}
	for _, flag := range []string{"--no-tools", "--no-mcp", ""} {
		t.Run("run"+flag, func(t *testing.T) {
			flags := args
			if flag != "" {
				flags = append(flags, flag)
			}
			o, err := env.Parse(flags, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			rt := &sessionRuntime{ctx: t.Context(), base: o, stderr: io.Discard, interactive: true}
			if err = rt.load(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer rt.close()
			// This case exercises replacing a live registration. Without the
			// barrier session_start may cancel it before the first HTTP request.
			if flag == "" {
				if _, timedOut := rt.current.mcpSession.WaitStartup(t.Context(), 5*time.Second); timedOut {
					t.Fatal("initial registration did not finish")
				}
				rt.current.refreshTools()
			}
			client := &llm.Client{
				Provider: "fixture",
				Model:    "demo",
				API:      "openai-completions",
				HTTP:     srv.Client(),
				BaseURL:  srv.URL,
			}
			control := newController(client)
			c := chat.New(client, rt.current.active, new(session.Log), nil)
			rt.bind(c, control)
			rows := control.MCPServers()
			if flag != "" {
				if len(rows) != 0 || first.Load() != 0 || second.Load() != 0 {
					t.Fatal(rows, first.Load(), second.Load())
				}
				return
			}
			if len(rows) != 2 || rows[0].State != "disabled" || rows[1].Name != "local-docs" || !rows[1].Temporary ||
				rows[1].Tools != 1 ||
				first.Load() != 1 ||
				second.Load() != 1 {
				t.Fatal(rows, first.Load(), second.Load())
			}
			if err := control.ManageMCP(t.Context(), "exposure:deferred", "local-docs", nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			if got := control.MCPServers()[1].Exposure; got != "deferred" {
				t.Fatal(got)
			}
			if err := control.ManageMCP(t.Context(), "exposure:direct", "local-docs", nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			if err := c.Prompt(t.Context(), "next", func(agent.Event) {}); err != nil {
				t.Fatal(err)
			}
			if rows := control.MCPServers(); len(rows) != 1 || rows[0].Name != "file-docs" || turns.Load() != 1 ||
				second.Load() != 1 {
				t.Fatal(rows, turns.Load(), second.Load())
			}
			if got, err := os.ReadFile(cfgPath); err != nil || string(got) != config {
				t.Fatal(string(got), err)
			}
		})
	}
}

func TestExtensionMCPEvents(t *testing.T) {
	dir := t.TempDir()
	a := writeMCPFixture(t, filepath.Join(dir, "register.ts"), `export default pi=>{
  pi.registerMcpServer("initial",{command:"start"});
  pi.on("turn_start",()=>{
   pi.registerMcpServer("extra",{command:"next",exposure:"codemode-deferred",toolExposure:{"*":"codemode-deferred"}});
   pi.unregisterMcpServer("initial");
  });
 }`)
	b := writeMCPFixture(t, filepath.Join(dir, "observe.ts"), `export default pi=>{
  pi.on("mcp_servers_change",(event,ctx)=>{
   const server=event.servers.find(x=>x.name==="extra");
   if(server.config.exposure!=="codemode"||server.config.toolExposure["*"]!=="codemode")throw Error("exposure alias");
   ctx.ui.notify(event.servers.map(x=>x.name).join(","));
   pi.unregisterMcpServer("extra");
   if(event.servers.length===1)pi.registerMcpServer("from-hook",{command:"last"});
   server.config.command="changed";
  });
 }`)
	loader := newExtensionLoader()
	local, err := tools.Select(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	set, err := loader.Bind(t.Context(), local, []string{a, b}, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	notes := set.Observe(t.Context(), agent.Event{Type: "turn_start"})
	if strings.Join(notes, "/") != "initial,extra/extra/extra,from-hook" {
		t.Fatal(notes)
	}
	got := loader.Servers.List()
	if len(got) != 2 || !strings.Contains(string(got[0].Config), `"next"`) || got[1].ExtensionPath != b {
		t.Fatal(got)
	}
}

func TestExtensionMCPServerOwnership(t *testing.T) {
	dir := t.TempDir()
	a := writeMCPFixture(t, filepath.Join(dir, "a.ts"), `export default pi=>{
 pi.registerMcpServer("my-docs",{command:"example",args:["one"]});
 }`)
	b := writeMCPFixture(t, filepath.Join(dir, "b.ts"), `export default pi=>{
 const spec={url:"https://example.test/mcp"};
 pi.unregisterMcpServer("my-docs");
 for(const [name,config] of [["my-docs",spec],["my_docs",spec],["bad/name",spec],["bad",{url:"file:///abc"}],["both",{...spec,command:"no"}],["bad",{...spec,exposure:"all"}]]){
 try{ pi.registerMcpServer(name,config); }catch(e){continue}
 throw Error("accepted "+name);
 }
 pi.registerMcpServer("owned",spec);
 pi.unregisterMcpServer("owned");
 }`)
	loader := newExtensionLoader()
	if _, err := loader.Providers(t.Context(), []string{a, b}, false, nil); err != nil {
		t.Fatal(err)
	}
	entries, rev := loader.Servers.Snapshot(0)
	if len(entries) != 1 || rev != 3 || entries[0].ExtensionPath != a || entries[0].Name != "my-docs" {
		t.Fatal(entries, rev)
	}
	entries[0].Config[0] = '!'
	if got := loader.Servers.List(); !json.Valid(got[0].Config) {
		t.Fatal(got)
	}
	if entries, next := loader.Servers.Snapshot(rev); entries != nil || rev != next {
		t.Fatal(entries, next)
	}
}
