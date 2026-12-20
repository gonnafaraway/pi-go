package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestReplyDuringStream(t *testing.T) {
	s := queuedScreen(t)
	s.options.Display.CodeIndent = "   "
	s.colors = palette{"syntaxKeyword": "#dd0000", "syntaxNumber": "#00dd00", "mdHeading": "#00ff00"}
	m := agent.Message{Role: "assistant"}
	s.event(agent.Event{Type: "message_start", Message: &m})
	var text string
	for _, part := range []string{"# Ответ\n\n``", "`g", "o\nfunc сумма() int {", "\n return 42", "\n}\n```\n", "\n**Готово**"} {
		text += part
		s.event(agent.Event{Type: "message_update", Delta: part})
		want := s.reply(text, nil)
		if s.stream.preview != want || s.transcript.Len() != 0 {
			t.Fatalf("delta %q: %q, want %q", part, s.stream.preview, want)
		}
		if strings.Contains(text, "func") {
			if len(s.stream.blocks) != 1 || !strings.Contains(ansi.Strip(s.view.GetContent()), "   func сумма") ||
				!strings.Contains(s.stream.preview, s.colors.style("syntaxKeyword").Render("func")) {
				t.Fatalf("unhighlighted frame: %q", s.stream.preview)
			}
		}
	}
	s.searching = true
	s.query = "Готово"
	s.refresh(false)
	if s.matches != 1 {
		t.Fatal(s.matches)
	}
	s.searching = false
	old := s.stream.preview
	s.watcher = new(themeWatcher)
	s.Update(themeUpdate{source: s.watcher, colors: palette{"syntaxKeyword": "#0000ff"}})
	if s.stream.preview == old || s.stream.preview != s.reply(text, nil) {
		t.Fatal("stale theme")
	}
	s.watcher = nil
	preview := s.stream.preview
	m.Content = agent.Text(text)
	s.event(agent.Event{Type: "message_end", Message: &m})
	if s.stream.preview != "" || s.stream.blocks != nil || s.transcript.String() != preview+"\n" {
		t.Fatal(s.transcript.String())
	}
}

func TestReplyReplacementAndCancellation(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		s := queuedScreen(t)
		m := agent.Message{Role: "assistant", Content: agent.Text("corrected")}
		s.event(agent.Event{Type: "message_start", Message: &m})
		s.event(agent.Event{Type: "message_update", Delta: "~~~go\nvar 名 = 3\x1b]52;test\a"})
		if strings.Contains(s.stream.preview, "\x1b]52;") || strings.Contains(s.stream.preview, "\a") {
			t.Fatal("terminal control escaped filter")
		}
		if cancel {
			s.finishTurn(finished{err: context.Canceled})
		} else {
			s.event(agent.Event{Type: "message_end", Message: &m})
		}
		got := ansi.Strip(s.transcript.String())
		if strings.Contains(got, "var 名") != cancel || strings.Contains(got, "corrected") == cancel ||
			s.stream.blocks != nil {
			t.Fatal(got)
		}
	}
}

func BenchmarkReplyFrames(b *testing.B) {
	s := queuedScreen(b)
	block := "```go\n" + strings.Repeat("func sum(x int) int { return x + 7 }\n", 48) + "```\n\n"
	frames := make([]string, 12)
	for i := range frames {
		frames[i] = block + strings.Repeat("New text. ", i+1)
	}
	for _, cached := range []bool{false, true} {
		name := "fresh"
		if cached {
			name = "cached"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var stream *replyStream
				if cached {
					stream = new(replyStream)
				}
				for _, text := range frames {
					if s.reply(text, stream) == "" {
						b.Fatal("missing reply")
					}
				}
			}
		})
	}
}
