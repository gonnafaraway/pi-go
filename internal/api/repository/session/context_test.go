package session

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestRepeatedCompactionAfterEdit(t *testing.T) {
	log, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, text := range []string{"old", "removed", "retained", "latest"} {
		if err = log.Append(agent.Message{Role: "user", Content: agent.Text(text)}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, *log.Leaf())
	}
	if _, err = log.SaveCompaction(3, agent.Compaction{Summary: "first", TokensBefore: 100}); err != nil {
		t.Fatal(err)
	}
	if err = log.appendEntry(
		Entry{Type: "context_edit", TargetID: ids[1], Replacement: json.RawMessage("null")},
	); err != nil {
		t.Fatal(err)
	}
	if h := log.History(); len(h) != 3 || Text(h[1]) != "retained" {
		t.Fatal(h)
	}
	if err = log.Append(agent.Message{Role: "bashExecution", ExcludeFromContext: true}); err != nil {
		t.Fatal(err)
	}
	if id, err := log.SaveCompaction(
		2,
		agent.Compaction{Summary: "second", TokensBefore: 80},
	); err != nil ||
		id != ids[2] {
		t.Fatal(id, err)
	}
	restored, err := Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	if h := restored.History(); len(h) != 3 || Text(h[1]) != "retained" || Text(h[2]) != "latest" {
		t.Fatal(h)
	}
}
