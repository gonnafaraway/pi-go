package tui

import (
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// terminalStream batches only the terminal's text deltas. The journal,
// extensions and RPC still receive every original event. A control event
// cannot overtake text buffered by the preceding provider callback.
type terminalStream struct {
	send          func(tea.Msg)
	mu            sync.Mutex
	text          strings.Builder
	timer         *time.Timer
	writes        map[int][]byte
	writesChanged bool
}

func (s *terminalStream) emit(e agent.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Type != "message_update" {
		s.flushLocked()
		if e.Type == "message_start" || e.Type == "message_end" {
			s.writes = nil
		}
		s.send(e)
		return
	}
	if e.Delta == "" && !s.acceptWrite(e.AssistantMessageEvent) {
		return
	}
	s.text.WriteString(e.Delta)
	if s.text.Len() >= 64<<10 {
		s.flushLocked()
	} else if s.timer == nil {
		s.timer = time.AfterFunc(time.Second/60, s.flush)
	}
}

func (s *terminalStream) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushLocked()
}

func (s *terminalStream) flushLocked() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.writesChanged {
		s.writesChanged = false
		s.send(s.writeFrame())
	}
	if s.text.Len() == 0 {
		return
	}
	text := s.text.String()
	s.text.Reset()
	s.send(agent.Event{Type: "message_update", Delta: text})
}
