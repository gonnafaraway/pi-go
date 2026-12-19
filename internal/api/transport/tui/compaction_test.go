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
			TokensBefore: 999,
			Kept:         []agent.Message{{Role: "user", Content: agent.Text("retained text")}},
			Usage:        &agent.Usage{Cost: &agent.Cost{Total: 0.125}},
		}
		if automatic {
			s.Update(agent.Event{Type: "compaction_end", Compaction: result})
		} else {
			s.Update(finished{compaction: result})
		}
		got := s.transcript.String()
		if strings.Contains(got, "discarded") || !strings.Contains(got, "999") || !strings.Contains(got, "$0.125000") ||
			!strings.Contains(
				got,
				"/tree",
			) || !strings.Contains(got, "retained text") || !strings.Contains(got, "new summary") ||
			strings.Index(
				got,
				"retained text",
			) > strings.Index(
				got,
				"new summary",
			) || s.editor.Value() != "draft" || len(s.history) != 1 {
			t.Fatal(got)
		}
		result.Kept = nil
		s.redrawCompaction(result)
		if strings.Contains(s.transcript.String(), "earlier messages") {
			t.Fatal("notice duplicated summary")
		}
	}
}
