package session

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestInterruptedSession(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conversation.jsonl")
	header, err := json.Marshal(
		map[string]any{
			"type":      "session",
			"version":   3,
			"cwd":       dir,
			"id":        "interrupted",
			"timestamp": "2026-01-02T00:00:00Z",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(
		"broken line\n" + string(
			header,
		) + "\n" + `{"type":"message","id":"a","parentId":null,"message":{"role":"user","content":"first","timestamp":1}}
{"type":"message"
{"type":"message","id":"b","parentId":"a","message":{"role":"user","content":"second","timestamp":2}}
{"type":"message","id":"c","mess`,
	)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := headerID(path); got != "interrupted" {
		t.Errorf("header = %q", got)
	}
	list, err := List(t.Context(), dir)
	if err != nil || len(list) != 1 || list[0].Count != 2 {
		t.Errorf("index %v: %v", list, err)
	}
	invalid := filepath.Join(dir, "later.jsonl")
	if err := os.WriteFile(invalid, []byte("unfinished"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(invalid, later, later); err != nil {
		t.Fatal(err)
	}
	log, history, err := Open(dir, "", true, false)
	if err != nil || log.Path != path || len(history) != 2 || Text(history[1]) != "second" {
		t.Fatal(history, err)
	}
	before, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, before) {
		t.Fatal("opening modified the journal", err)
	}
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("third"), Timestamp: 3}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(data, append(raw, '\n')) {
		t.Fatal("missing boundary after broken tail", err)
	}
	again, err := Load(path)
	if err != nil || len(again.History()) != 3 || Text(again.History()[2]) != "third" {
		t.Fatal(err)
	}
	if root := os.Getenv("PI_TEST_PI_NPM"); root != "" {
		script := filepath.Join("..", "..", "..", "..", "benchmarks", "session-interop.mjs")
		cmd := exec.CommandContext(t.Context(), "node", script, root, "recover", path)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
	}
}

func TestInterruptedSessionRejectsBrokenStructure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.jsonl")
	const header = `{"type":"session","id":"fixture","version":3}` + "\n"
	for _, data := range []string{"{", "invalid\n{}\n" + header, header + `{"type":"message","id":"a","parentId":"unknown","message":{"role":"user","content":"bad"}}`, header + `{"type":"message","id":"a","message":42}`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("accepted structurally invalid journal", data)
		}
	}
}
