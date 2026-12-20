package chat

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func TestCompressionRetainsFileOperationsAcrossReload(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	appendMessage := func(m agent.Message) {
		t.Helper()
		if err := log.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	call := func(name, path string) agent.Block {
		return agent.Block{Type: "toolCall", Name: name, Arguments: json.RawMessage(`{"path":"` + path + `"}`)}
	}
	appendMessage(agent.Message{Role: "user", Content: agent.Text("start")})
	appendMessage(agent.Message{Role: "assistant", Content: []agent.Block{
		call("read", "b"), call("write", "z"), call("read", "a"), call("read", "b"), call("other", "skip"),
	}})
	appendMessage(agent.Message{Role: "user", Content: agent.Text("next")})
	compact := func() agent.Compaction {
		t.Helper()
		c := New(new(splitModel), nil, log, log.History())
		c.ConfigureCompaction(100, 10, 1, true)
		result, err := c.Compact(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := compact()
	if !strings.HasSuffix(
		first.Summary,
		"\n\n<read-files>\na\nb\n</read-files>\n\n<modified-files>\nz\n</modified-files>",
	) {
		t.Fatal(first.Summary)
	}
	log, err = session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	appendMessage(agent.Message{Role: "assistant", Content: []agent.Block{call("edit", "a"), call("read", "z")}})
	appendMessage(agent.Message{Role: "user", Content: agent.Text("last")})
	second := compact()
	if !slices.Equal(second.Details.ReadFiles, []string{"b"}) ||
		!slices.Equal(second.Details.ModifiedFiles, []string{"a", "z"}) {
		t.Fatal(second.Details)
	}
	if len(second.Kept) != 1 || session.Text(second.Kept[0]) != "last" {
		t.Fatal(second.Kept)
	}
}

func TestCompactionBudget(t *testing.T) {
	history := []agent.Message{
		{Role: "system", SystemFields: &agent.SystemFields{Sections: json.RawMessage(`{"rules":"removed text"}`)}},
		{Role: "user", Content: agent.Text("Summary of previous conversation:\nreal user input")},
		{Role: "system", SystemFields: &agent.SystemFields{Sections: json.RawMessage(`{"rules":"new"}`)}},
		{Role: "assistant", Content: agent.Text("🙂")},
		{Role: "assistant", StopReason: "aborted"},
	}
	if got := thresholdCut(history, 0); got != 3 {
		t.Fatal(got)
	}
	if got := estimateContext(history); got != history[1].EstimatedTokens()+2 {
		t.Fatal(got)
	}
	if got := thresholdCut(history, 1000); got != 0 {
		t.Fatal(got)
	}
}
