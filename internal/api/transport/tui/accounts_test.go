package tui

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type testAccounts struct {
	pickerModels
	called string
}

func (a *testAccounts) AccountProviders(logout bool) ([]string, error) {
	if logout {
		return []string{"demo"}, nil
	}
	return []string{"demo", "other"}, nil
}

func (a *testAccounts) ChangeAccount(
	_ context.Context,
	name string,
	logout, apiKey bool,
	_ *os.File,
	_ io.Writer,
) error {
	a.called = name
	return nil
}

func TestAccountPicker(t *testing.T) {
	log := new(session.Log)
	control := new(testAccounts)
	s := newScreen(t.Context(), env.Options{}, chat.New(echo{}, echo{}, log, nil), log, control)
	s.submit("/login", false)
	if s.picker == nil || len(s.picker.visible) != 2 {
		t.Fatal("missing login choices")
	}
	s.Update(tea.PasteMsg{Content: "OTHER"})
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || s.picker != nil || control.called != "" {
		t.Fatal("terminal command did not defer")
	}
	run := accountCommand{control: control, provider: "other", ctx: s.ctx}
	run.SetStdout(io.Discard)
	run.SetStdin(strings.NewReader(""))
	if err := run.Run(); err != nil || control.called != "other" {
		t.Fatal("wrong sign-in provider", err)
	}
	s.Update(accountResult{provider: "other"})
	if !strings.Contains(s.status, "other") {
		t.Fatal(s.status)
	}
	s.submit("/logout", false)
	if s.picker == nil || len(s.picker.visible) != 1 || s.picker.visible[0].id != "demo" {
		t.Fatal("listed an unconfigured account")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	for _, input := range []string{"/login demo fixture-secret", "/login\tdemo fixture-secret", "/login\nfixture-secret"} {
		if cmd := s.submit(input, false); cmd != nil || strings.Contains(s.status, "fixture-secret") {
			t.Fatal("unexpected argument accepted")
		}
	}
	s.cancel = func() {}
	s.submit("/login demo", false)
	if len(s.history) != 0 || len(s.queue.Next(false)) != 0 || len(s.chat.History()) != 0 {
		t.Fatal("account command entered chat history")
	}
}
