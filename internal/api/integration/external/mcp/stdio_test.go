package mcp

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestStdio(t *testing.T) {
	if os.Getenv("PI_GO_MCP_HELPER") == "1" {
		scan := bufio.NewScanner(os.Stdin)
		enc := json.NewEncoder(os.Stdout)
		for scan.Scan() {
			var req struct {
				ID     int
				Method string
				Params struct {
					Name string
					Meta struct{ ProgressToken int } `json:"_meta"`
				}
			}
			if err := json.Unmarshal(scan.Bytes(), &req); err != nil {
				os.Exit(1)
			}
			var result object
			switch req.Method {
			case "initialize":
				result = object{"protocolVersion": "2025-06-18"}
			case "notifications/initialized":
				continue
			case "tools/list":
				result = object{"tools": []object{{"name": "test-tool", "inputSchema": object{"type": "object"}}}}
			case "tools/call":
				if req.Params.Meta.ProgressToken != req.ID {
					os.Exit(4)
				}
				if err := enc.Encode(
					object{
						"method": "notifications/progress",
						"params": object{"progressToken": req.ID, "progress": 0.5},
					},
				); err != nil {
					os.Exit(5)
				}
				result = object{"content": []object{{"type": "text", "text": req.Params.Name}}}
			default:
				os.Exit(2)
			}
			if err := enc.Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
				os.Exit(3)
			}
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "mcp.json")
	data, err := json.Marshal(
		object{
			"mcpServers": object{
				"example": config{
					Command: exe,
					Args:    []string{"-test.run=^TestStdio$"},
					Env:     map[string]string{"PI_GO_MCP_HELPER": "1"},
				},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	local, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	set, err := (Files{Paths: file}).Connect(t.Context(), local)
	if err != nil {
		t.Fatal(err)
	}
	defer set.Close()
	if len(set.Definitions()) != 2 {
		t.Fatal(set.Definitions())
	}
	var update agent.ToolUpdate
	ctx := agent.WithProgress(t.Context(), func(u agent.ToolUpdate) { update = u })
	got, err := set.Execute(ctx, "mcp__example__test_tool", json.RawMessage("{}"))
	if len(update.Content) != 1 || update.Content[0].Text != "Progress 0.5" || update.Details["server"] != "example" ||
		update.Details["tool"] != "test-tool" {
		t.Fatal(update)
	}
	if err != nil || got != "test-tool" {
		t.Fatalf("call: %s %v", got, err)
	}
}
