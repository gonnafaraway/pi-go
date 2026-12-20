package tui

import (
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Redraw from the immutable event snapshot. An automatic compaction may
// already be followed by the next model request on the worker goroutine.
func (s *screen) redrawCompaction(result *agent.Compaction) {
	s.stream = replyStream{}
	s.prompts = nil
	s.pictures = nil
	s.transcript.Reset()
	s.tokens = 0
	for _, m := range result.Kept {
		s.message(m)
	}
	kept := s.transcript.String()
	s.transcript.Reset()
	if kept != "" {
		notice := fmt.Sprintf(
			"[earlier messages compacted] %d tokens before compaction. /tree shows the full history.",
			result.TokensBefore,
		)
		s.transcript.WriteString(s.colors.style("muted").Render(notice) + "\n")
		for i := range s.prompts {
			s.prompts[i] += s.transcript.Len()
		}
		for i := range s.pictures {
			s.pictures[i].offset += s.transcript.Len()
		}
		s.transcript.WriteString(kept)
	}
	s.transcript.WriteString("\n" + s.colors.style("accent").Bold(true).Render("Compaction summary") + "\n")
	s.transcript.WriteString(s.markdown(safe(result.Summary)) + "\n")
	if result.Usage != nil {
		s.tokens += result.Usage.TotalTokens
		if cost := result.Usage.Cost; cost != nil && cost.Total > 0 {
			_, _ = fmt.Fprintf(&s.transcript, "Summary cost $%.6f\n", cost.Total)
		}
	}
	s.refresh(true)
}
