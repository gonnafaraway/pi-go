package tui

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (s *screen) compactionNotice(tokens int) string {
	style := func(role string) lipgloss.Style {
		text := s.colors.style(role)
		if bg := s.colors["customMessageBg"]; bg != "" {
			text = text.Background(lipgloss.Color(bg))
		}
		return text
	}
	label := style("customMessageLabel").Bold(true).Render("[earlier messages compacted]")
	body := message.NewPrinter(language.English).
		Sprintf("Messages before this point (%d tokens) were compacted into the summary below. ", tokens)
	return "\n\n" + label + "\n\n" + style(
		"customMessageText",
	).Render(body) +
		style(
			"dim",
		).Render("/tree shows the full history.") +
		"\n\n"
}

// Redraw from the immutable event snapshot. An automatic compaction may
// already be followed by the next model request on the worker goroutine.
func (s *screen) redrawCompaction(result *agent.Compaction) {
	s.selection = textSelection{}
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
		s.transcript.WriteString(s.compactionNotice(result.TokensBefore))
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
