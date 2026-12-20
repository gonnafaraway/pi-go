package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// PI_TEST_PI_NPM points to an isolated npm installation of the original CLI.
func TestPiSessionInterop(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_NPM")
	if root == "" {
		t.Skip("set PI_TEST_PI_NPM to an installation of pi-coding-agent")
	}
	run := func(action, file string) string {
		t.Helper()
		script := filepath.Join("..", "..", "..", "..", "benchmarks", "session-interop.mjs")
		cmd := exec.CommandContext(t.Context(), "node", script, root, action, file)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v\n%s", action, err, stderr.String())
		}
		return string(out)
	}
	file := run("create", t.TempDir())
	log, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	h := log.History()
	if log.Name != "Pi → Go" || len(h) != 6 || h[0].Role != "system" || Text(h[0]) != "base\n\npatch" ||
		Text(
			h[2],
		) != "исправлено" || Text(h[3]) != "branch note" || h[4].Custom == nil || h[4].Custom.Display || Text(h[5]) != "more" {
		t.Fatalf("%s %#v", log.Name, h)
	}
	if got := log.Selection(); got.Provider != "openai" || got.ID != "gpt-4o" || got.Thinking != "low" {
		t.Fatal(got)
	}
	if len(log.Labels()) != 1 || log.Stats().Tokens.Total != 45 || log.Stats().ToolCalls != 1 ||
		log.Stats().ToolResults != 1 {
		t.Fatal(log.Labels(), log.Stats())
	}
	for id := range log.Labels() {
		if err = log.LabelEntry(id, "go bookmark"); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		log.Rename("Go → Pi"), log.SaveUsage(&agent.Usage{Input: 4, TotalTokens: 4, Cost: &agent.Cost{}}), log.SaveThinking("high"),
		log.AppendCustom("go-state", json.RawMessage(`{"author":"Go"}`)),
		log.Append(agent.Message{Role: "user", Content: agent.Text("Go question"), Timestamp: 100}),
		log.Append(agent.Message{Role: "assistant", Provider: "openai", API: "openai-responses", Model: "gpt-4o", StopReason: "stop", Content: agent.Text("Go answer"), Timestamp: 110, Usage: &agent.Usage{Cost: &agent.Cost{}}}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = log.SaveCompaction(2, agent.Compaction{Summary: "Go summary", TokensBefore: 70}); err != nil {
		t.Fatal(err)
	}
	leaf := run("check", file)
	restored, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	h = restored.History()
	if restored.Name != "round trip" || restored.Leaf() == nil || *restored.Leaf() != leaf ||
		len(h) != 5 || Text(h[4]) != "назад в Go" {
		t.Fatal(restored.Name, leaf, h)
	}
}
