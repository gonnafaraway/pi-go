package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestListIndexesBranchesWithoutReplaying(t *testing.T) {
	dir := t.TempDir()
	root, _, err := Open(dir, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []agent.Message{{Role: "user", Content: agent.Text("start")}, {Role: "toolResult", Content: agent.Text("irrelevant")}, {Role: "assistant", Content: agent.Text("finish")}} {
		if err := root.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	fork, _, err := root.Fork("", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = fork.Rename("fork"); err != nil {
		t.Fatal(err)
	}
	items, err := List(t.Context(), dir)
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	for _, item := range items {
		if item.CWD == "" || item.First != "start" || item.Count != 2 || item.Messages != "start\nfinish\n" {
			t.Fatal(item)
		}
		if item.ID == fork.ID && (item.ParentSession != root.Path || item.Name != "fork") {
			t.Fatal("missing parent", item)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	log := Log{Path: root.Path}
	err = log.readEntries(ctx, func(e Entry) { cancel() })
	cancel()
	if !errors.Is(err, context.Canceled) || len(log.entries) != 0 {
		t.Fatal("scan not cancelled", err)
	}
	loaded, err := Load(root.Path)
	if err != nil || len(loaded.entries) != 3 || !strings.Contains(string(loaded.entries[1].raw), "irrelevant") {
		t.Fatal("session data lost", err)
	}
}
