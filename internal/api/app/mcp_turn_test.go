package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type switchServerModel struct{ calls int }

func (m *switchServerModel) Complete(
	_ context.Context,
	_ []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	m.calls++
	active := false
	for _, tool := range tools {
		if tool.Name == "mcp__docs__read" {
			active = true
		}
	}
	if active != (m.calls == 1) {
		return agent.Message{}, fmt.Errorf("unexpected docs visibility on call %d", m.calls)
	}
	if m.calls > 1 {
		return agent.Message{Content: agent.Text("finished")}, nil
	}
	var blocks []agent.Block
	for i, name := range []string{"replace", "mcp__docs__read", "detach", "mcp__docs__read"} {
		blocks = append(
			blocks,
			agent.Block{ID: fmt.Sprint(i), Type: "toolCall", Name: name, Arguments: json.RawMessage("{}")},
		)
	}
	return agent.Message{Content: blocks}, nil
}

func TestExtensionMCPChangesBetweenToolCalls(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var called atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var result string
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			result = `{"tools":[{"name":"read","inputSchema":{"type":"object"}}]}`
		case "tools/call":
			called.Add(1)
			if r.URL.Path != "/replacement" {
				t.Errorf("called old server %s", r.URL.Path)
			}
			result = `{"content":[{"type":"text","text":"replacement result"}]}`
		default:
			t.Error(req.Method)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, result)
	}))
	defer srv.Close()
	path := writeMCPFixture(t, filepath.Join(dir, "switch.ts"), fmt.Sprintf(`export default pi=>{
 const add=suffix=>pi.registerMcpServer("docs",{url:%q+suffix,exposure:"direct"});
 add("/original");
 for (const name of ["replace","detach"]) pi.registerTool({
  name,description:name,parameters:{type:"object"},
  execute(){
   if(name==="replace") add("/replacement");
   else pi.unregisterMcpServer("docs");
   return {content:[{type:"text",text:name}]};
  }
 });
}`, srv.URL))
	o, err := env.Parse(
		[]string{"--provider", "ollama", "--offline", "--agent-dir", dir, "--no-approve", "-e", path},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	rt := &sessionRuntime{ctx: t.Context(), base: o, stderr: io.Discard, interactive: true}
	if err = rt.load(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer rt.close()
	model := new(switchServerModel)
	control := newController(&llm.Client{Provider: "ollama", Model: "demo"})
	c := chat.New(model, rt.current.active, new(session.Log), nil)
	rt.bind(c, control)
	var results []agent.Message
	err = c.Prompt(t.Context(), "run", func(e agent.Event) {
		if e.Type == "tool_execution_end" {
			results = append(results, *e.Result)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 || results[0].IsError || results[1].IsError || results[2].IsError || !results[3].IsError ||
		!strings.Contains(
			session.Text(results[1]),
			"replacement result",
		) || called.Load() != 1 || len(control.MCPServers()) != 0 {
		t.Fatal(results, called.Load(), control.MCPServers())
	}
}
