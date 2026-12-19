package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func queuedScreen(t testing.TB) *screen {
	t.Helper()
	log := new(session.Log)
	s := newScreen(t.Context(), env.Options{}, chat.New(echo{}, echo{}, log, nil), log, nil)
	s.send = func(v tea.Msg) { s.Update(v) }
	s.cancel = func() {}
	return s
}

func TestDequeueRestoresDraft(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		s := queuedScreen(t)
		stopped := false
		s.cancel = func() { stopped = true }
		s.submit("follow", true)
		s.submit("steer", false)
		s.editor.SetValue("draft")
		if cancel {
			s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		} else {
			s.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModAlt})
		}
		if _, _, n := s.queue.State(); n != 0 || s.editor.Value() != "steer\n\nfollow\n\ndraft" || stopped != cancel {
			t.Fatalf("cancel=%v stopped=%v queue=%d draft=%q", cancel, stopped, n, s.editor.Value())
		}
	}
}

func TestQueueDuringCompaction(t *testing.T) {
	s := queuedScreen(t)
	s.compacting = true
	s.submit("first", true)
	s.submit("steer", false)
	s.submit("last", true)
	s.editor.SetValue("draft")
	_, cmd := s.Update(finished{compaction: &agent.Compaction{Summary: "compacted"}})
	if cmd == nil || s.compacting {
		t.Fatal("missing queued turn")
	}
	s.Update(cmd())
	var got []string
	for _, m := range s.chat.History() {
		if m.Role == "user" {
			got = append(got, session.Text(m))
		}
	}
	if strings.Join(got, ",") != "first,steer,last" || s.editor.Value() != "draft" {
		t.Fatal(got, s.editor.Value())
	}
	for _, err := range []error{context.Canceled, errors.New("compaction error")} {
		s := queuedScreen(t)
		s.compacting = true
		s.submit("keep", true)
		s.Update(finished{err: err})
		if s.editor.Value() != "keep" || s.afterCompaction != "" {
			t.Fatal("lost input on failure")
		}
	}
}

func TestLateInputStaysInChat(t *testing.T) {
	s := queuedScreen(t)
	s.submit("/quit", true)
	_, cmd := s.Update(finished{})
	if cmd == nil {
		t.Fatal("late submission dropped")
	}
	s.Update(cmd())
	if len(s.chat.History()) != 2 || session.Text(s.chat.History()[0]) != "/quit" {
		t.Fatal("queued text was dispatched as a command")
	}
}
