package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestTerminalStreamBoundaries(t *testing.T) {
	var got []string
	stream := terminalStream{send: func(msg tea.Msg) {
		e := msg.(agent.Event)
		if e.Type == "message_update" {
			got = append(got, e.Delta)
		} else {
			got = append(got, e.Type)
		}
	}}
	for _, text := range []string{"a", "b", "界", "c"} {
		stream.emit(agent.Event{Type: "message_update", Delta: text})
	}
	stream.emit(agent.Event{Type: "message_end"})
	stream.emit(agent.Event{Type: "message_update", Delta: "tail"})
	stream.flush()
	stream.flush()
	if len(got) < 3 || !slices.Equal(got[len(got)-2:], []string{"message_end", "tail"}) ||
		strings.Join(got[:len(got)-2], "") != "ab界c" {
		t.Fatal(got)
	}
}

func TestTerminalStreamDoesNotWaitForNextToken(t *testing.T) {
	got := make(chan string, 1)
	stream := terminalStream{send: func(msg tea.Msg) { got <- msg.(agent.Event).Delta }}
	defer stream.flush()
	stream.emit(agent.Event{Type: "message_update", Delta: "partial"})
	select {
	case text := <-got:
		if text != "partial" {
			t.Fatal(text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing scheduled update")
	}
}

func TestLongLineWrappingAndSearch(t *testing.T) {
	s := queuedScreen(t)
	text := strings.Repeat("x界e\u0301👩‍💻", 64) + "unique"
	s.transcript.WriteString(text)
	for _, width := range []int{36, 87, 21} {
		s.resize(width, 18)
		got := ansi.Strip(s.view.GetContent())
		if strings.ReplaceAll(got, "\n", "") != text {
			t.Fatal("lost graphemes")
		}
		for line := range strings.SplitSeq(got, "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatal("wide line", width, line)
			}
		}
	}
	s.searching = true
	s.query = text
	s.highlight()
	if s.matches != 1 {
		t.Fatal("visual line breaks affected search")
	}
	s.searchKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.view.SoftWrap || !strings.HasSuffix(s.view.GetContent(), "unique") {
		t.Fatal("search damaged transcript")
	}
}
