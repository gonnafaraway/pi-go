package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestShareRequiresConfirmation(t *testing.T) {
	s := queuedScreen(t)
	s.cancel = nil
	s.options.AgentDir = t.TempDir()
	t.Setenv("RADIUS_API_KEY", "fixture")
	for _, action := range []string{"/share gist", "/share radius", "/share"} {
		if cmd := s.submit(action, false); cmd != nil || s.pendingShare == nil || s.shareCancel != nil {
			t.Fatal("shared without confirmation")
		}
		if s.pendingShare.Radius() != (action != "/share gist") {
			t.Fatal("wrong destination")
		}
		s.Update(tea.PasteMsg{Content: "y"})
		if s.pendingShare == nil || strings.Contains(s.View().Content, "fixture") {
			t.Fatal("unexpected confirmation or exposed token")
		}
		_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if cmd != nil || s.pendingShare != nil {
			t.Fatal("cancel failed")
		}
	}
	s.submit("/share radius", false)
	_, cmd := s.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if cmd == nil || s.shareCancel == nil {
		t.Fatal("confirmation not recognized")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	result := cmd().(shareResult)
	if result.err == nil || result.link != "" {
		t.Fatal("cancelled share continued")
	}
	s.Update(result)
	if s.shareCancel != nil || len(s.history) != 0 || len(s.chat.History()) != 0 {
		t.Fatal("unexpected transcript change")
	}
}
