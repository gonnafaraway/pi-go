package session

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestSystemCheckpointAndLaterChanges(t *testing.T) {
	l, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	appendMessage := func(raw string) string {
		t.Helper()
		var m agent.Message
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		if err := l.Append(m); err != nil {
			t.Fatal(err)
		}
		return *l.Leaf()
	}
	appendMessage(
		`{"role":"system","content":"begin","sections":{"z":"old","a":"other"},"toolsAdded":[{"name":"first"},{"name":"second"}]}`,
	)
	kept := appendMessage(`{"role":"user","content":"retained"}`)
	appendMessage(
		`{"role":"system","content":"patch","sections":{"z":"updated","a":null},"toolsRemoved":[{"name":"first"}]}`,
	)
	appendMessage(`{"role":"assistant","content":"answer"}`)
	if id, err := l.SaveCompaction(
		3,
		agent.Compaction{Summary: "summary", TokensBefore: 100},
	); err != nil ||
		id != kept {
		t.Fatal(err, id)
	}
	appendMessage(
		`{"role":"system","content":"later","sections":{"b":"new"},"toolsAdded":[{"name":"first","metadata":{"id":7}}]}`,
	)
	appendMessage(`{"role":"user","content":"again"}`)
	if _, err = l.SaveCompaction(1, agent.Compaction{Summary: "again", TokensBefore: 100}); err != nil {
		t.Fatal(err)
	}
	restored, err := Load(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	h := restored.History()
	if len(h) != 3 || h[0].Role != "system" || Text(h[1]) != "Summary of previous conversation:\nagain" ||
		Text(h[2]) != "again" {
		t.Fatal(h)
	}
	var state agent.SystemState
	state.Apply(&h[0])
	if got := state.Prompt(); got != "begin\n\npatch\n\nlater\n\nupdated\n\nnew" {
		t.Fatal(got)
	}
	if len(h[0].ToolsAdded) != 2 || string(h[0].ToolsAdded[0]) != `{"name":"second"}` ||
		string(h[0].ToolsAdded[1]) != `{"name":"first","metadata":{"id":7}}` {
		t.Fatal("wrong tool state")
	}
}

func TestCompactionWithoutRetainedEntries(t *testing.T) {
	l := new(Log)
	for _, e := range []Entry{
		{Type: "message", Message: &agent.Message{Role: "user", Content: agent.Text("old")}},
		{Type: "message", Message: &agent.Message{Role: "user", Content: agent.Text("keep")}},
		{Type: "compaction", FirstKept: "missing", Summary: "dropped"},
		{Type: "branch_summary", Summary: ""},
	} {
		if err := l.appendEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	if h := l.History(); len(h) != 1 || Text(h[0]) != "Summary of previous conversation:\ndropped" {
		t.Fatal(h)
	}
}
