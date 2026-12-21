package tui

import (
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestLiveCompaction(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		s := queuedScreen(t)
		s.history = []string{"previous user input"}
		s.editor.SetValue("draft")
		s.transcript.WriteString("discarded text")
		result := &agent.Compaction{
			Summary:      "new summary",
			TokensBefore: 1234567,
			Kept:         []agent.Message{{Role: "user", Content: agent.Text("retained text")}},
			Usage:        &agent.Usage{Cost: &agent.Cost{Total: 0.125}},
		}
		if automatic {
			s.Update(agent.Event{Type: "compaction_end", Compaction: result})
		} else {
			s.Update(finished{compaction: result})
		}
		got := s.transcript.String()
		for _, want := range []string{"1,234,567 tokens", "$0.125000", "/tree", "retained text", "new summary"} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %s", want, got)
			}
		}
		wrongOrder := strings.Index(got, "retained text") > strings.Index(got, "new summary")
		if strings.Contains(got, "discarded") || wrongOrder ||
			s.editor.Value() != "draft" ||
			len(s.history) != 1 {
			t.Fatal(got)
		}
		result.Kept = nil
		s.redrawCompaction(result)
		if strings.Contains(s.transcript.String(), "earlier messages") {
			t.Fatal("notice duplicated summary")
		}
	}
}
