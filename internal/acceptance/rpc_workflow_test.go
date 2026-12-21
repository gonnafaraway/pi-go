package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/app"
)

// TestRPCWorkflow exercises every command in the pinned rpc-mode.ts through
// the application boundary, including the agent_settled synchronization barrier.
func TestRPCWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_MODEL", "")
	t.Setenv("PI_PROVIDER", "")
	// Keep the second prompt and reply, matching a five-token budget in Pi.
	if err := os.WriteFile(
		filepath.Join(dir, "settings.json"),
		[]byte(`{"compaction":{"keepRecentTokens":5}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Local reply"}}]}`)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer endpoint.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	in, commands, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	events, out := io.Pipe()
	defer func() { _ = commands.Close(); _ = events.Close(); _ = in.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = events.CloseWithError(ctx.Err()); _ = commands.Close() })
	defer stop()
	done := make(chan error, 1)
	argv := []string{
		"--agent-dir",
		dir,
		"--session-dir",
		dir,
		"--mode",
		"rpc",
		"--provider",
		"openai",
		"--base-url",
		endpoint.URL + "/v1",
		"--api-key",
		"fixture",
		"--models",
		"openai/chat-latest,openai/gpt-4o",
		"--no-approve",
		"--no-context-files",
		"--no-extensions",
		"--no-mcp",
		"--no-tools",
	}
	go func() {
		err := app.Run(ctx, argv, in, out, io.Discard)
		done <- err
		_ = out.CloseWithError(err)
	}()
	type object = map[string]any
	enc, dec := json.NewEncoder(commands), json.NewDecoder(events)
	seen := map[string]bool{}
	receive := func(kind string) object {
		t.Helper()
		for {
			var msg object
			if err := dec.Decode(&msg); err != nil {
				t.Fatal(err)
			}
			if msg["type"] == "error" {
				t.Fatal(msg)
			}
			if msg["type"] == kind {
				return msg
			}
		}
	}
	send := func(name string, args ...object) object {
		t.Helper()
		req := object{}
		if len(args) > 0 {
			req = args[0]
		}
		req["type"], req["id"] = name, name
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
		response := receive("response")
		if response["id"] != name || response["command"] != name || response["success"] != (name != "bash") {
			t.Fatal(response)
		}
		if name == "bash" && !strings.Contains(fmt.Sprint(response["error"]), "bash") {
			t.Fatal(response)
		}
		seen[name] = true
		data, _ := response["data"].(object)
		return data
	}
	for _, name := range []string{"get_commands", "get_state", "get_available_models", "get_available_thinking_levels", "get_messages", "get_last_assistant_text", "get_session_stats", "get_tree", "get_entries", "get_fork_messages", "abort", "abort_bash", "abort_retry", "clear_queue", "cycle_thinking_level"} {
		send(name)
	}
	if send("cycle_model")["isScoped"] != true {
		t.Fatal("missing model scope")
	}
	send("set_thinking_level", object{"level": "off"})
	send("set_model", object{"modelId": "chat-latest", "provider": "openai"})
	for _, name := range []string{"set_steering_mode", "set_follow_up_mode"} {
		send(name, object{"mode": "all"})
	}
	for _, name := range []string{"set_auto_retry", "set_auto_compaction"} {
		send(name, object{"enabled": false})
	}
	send("bash", object{"command": "echo disabled"})
	send("steer", object{"message": "queued"})
	send("follow_up", object{"message": "later"})
	if send("get_state")["pendingMessageCount"] != float64(2) {
		t.Fatal("missing queued inputs")
	}
	send("clear_queue")
	for range 2 {
		send("prompt", object{"message": "hello"})
		receive("agent_end")
		if event := receive("agent_settled"); event["aborted"] != false {
			t.Fatal(event)
		}
	}
	state := send("get_state")
	if state["messageCount"] != float64(5) || send("get_last_assistant_text")["text"] != "Local reply" {
		t.Fatal(state)
	}
	entries, ok := send("get_fork_messages")["messages"].([]any)
	if !ok || len(entries) != 2 {
		t.Fatal(entries)
	}
	fork, ok := entries[1].(object)
	if !ok {
		t.Fatal(entries)
	}
	send("set_session_name", object{"name": "RPC test"})
	if result := send("compact"); result["firstKeptEntryId"] != fork["entryId"] {
		t.Fatal(result, fork)
	}
	export := filepath.Join(dir, "session.html")
	send("export_html", object{"outputPath": export})
	if data, err := os.ReadFile(export); err != nil || !strings.Contains(string(data), "Local reply") {
		t.Fatal("missing HTML conversation", err)
	}
	send("clone")
	send("switch_session", object{"sessionPath": state["sessionFile"]})
	send("fork", object{"entryId": fork["entryId"]})
	send("new_session")
	if len(seen) != 33 || send("get_state")["messageCount"] != float64(0) {
		t.Fatal(seen)
	}
	_ = commands.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
