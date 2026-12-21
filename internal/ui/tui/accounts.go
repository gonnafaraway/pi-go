package tui

import (
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type accountControl interface {
	AccountProviders(logout bool) ([]string, error)
	ChangeAccount(ctx context.Context, provider string, logout, apiKey bool, in *os.File, out io.Writer) error
}

type accountResult struct {
	provider string
	logout   bool
	err      error
}

// Pause Bubble Tea's raw input while the provider runs its own terminal
// prompt. An API key must never pass through the editor or prompt history.
type accountCommand struct {
	control        accountControl
	ctx            context.Context
	provider       string
	logout, apiKey bool
	in             *os.File
	out            io.Writer
}

func (c *accountCommand) SetStdin(r io.Reader)  { c.in, _ = r.(*os.File) }
func (c *accountCommand) SetStdout(w io.Writer) { c.out = w }
func (c *accountCommand) SetStderr(io.Writer)   {}
func (c *accountCommand) Run() error {
	return c.control.ChangeAccount(c.ctx, c.provider, c.logout, c.apiKey, c.in, c.out)
}

func isAccountCommand(text string) bool {
	name := text
	if i := strings.IndexFunc(name, unicode.IsSpace); i >= 0 {
		name = name[:i]
	}
	return strings.EqualFold(name, "/login") || strings.EqualFold(name, "/logout") || strings.EqualFold(name, "/mcp")
}

func (s *screen) account(action, arg string) tea.Cmd {
	manager, ok := s.model.(accountControl)
	if !ok {
		s.status = "Account management unavailable"
		return nil
	}
	logout := action == "/logout"
	names, err := manager.AccountProviders(logout)
	if err != nil {
		s.status = safe(err.Error())
		return nil
	}
	if arg == "" {
		p := &treePicker{command: action, hint: "↑↓ select   Type to filter   Enter confirm   Esc back"}
		for _, name := range names {
			if strings.ContainsFunc(name, unicode.IsControl) {
				continue
			}
			p.rows = append(p.rows, treeRow{name, safe(name)})
		}
		if len(p.rows) == 0 {
			s.status = "No stored accounts"
			return nil
		}
		p.visible = p.rows
		s.picker = p
		return nil
	}
	name, apiKey := strings.CutSuffix(arg, " --api-key")
	if apiKey && logout || !slices.Contains(names, name) {
		s.status = "Choose a provider with " + action + ". Enter secrets only at the hidden prompt."
		return nil
	}
	cmd := &accountCommand{control: manager, ctx: s.ctx, provider: name, logout: logout, apiKey: apiKey}
	return terminalExec(cmd, func(err error) tea.Msg { return accountResult{name, logout, err} })
}

func (s *screen) accountDone(result accountResult) {
	switch {
	case result.err != nil:
		s.status = safe(result.err.Error())
	case result.logout:
		s.status = "Removed stored credentials for " + safe(result.provider)
	default:
		s.status = "Signed in to " + safe(result.provider) + ". Use /model to select a model."
	}
}
