package tui

import (
	"context"
	"io"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Startup dialogs run before project resources, themes or keybindings are
// trusted. Use only the bundled defaults and the existing dialog renderer.
type startupDialog struct {
	screen  *screen
	request *extensionRequest
}

func StartupUI(in io.Reader, out io.Writer) agent.ExtensionUI {
	return func(ctx context.Context, method string, fields map[string]any) any {
		switch method {
		case "input", "confirm", "select":
		default:
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		keys, err := loadKeys("")
		if err != nil {
			return nil
		}
		colors, err := loadPalette("", "system", terminalDark())
		if err != nil {
			return nil
		}
		s := &screen{ctx: ctx, width: 80, height: 24, colors: colors, editor: textarea.New()}
		s.setKeys(keys)
		req := &extensionRequest{method: method, fields: fields, reply: make(chan any, 1)}
		model := &startupDialog{screen: s, request: req}
		input, release := terminalInput(in)
		defer release()
		p := tea.NewProgram(model, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(out))
		if _, err := p.Run(); err != nil {
			return nil
		}
		select {
		case answer := <-req.reply:
			return answer
		default:
			return nil
		}
	}
}

func (d *startupDialog) Init() tea.Cmd {
	cmd := d.screen.openDialog(d.request)
	if d.screen.extensions.dialog == nil {
		return tea.Quit
	}
	return cmd
}

func (d *startupDialog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := d.screen
	if s.extensions.dialog == nil {
		return d, tea.Quit
	}
	if v, ok := msg.(tea.WindowSizeMsg); ok {
		s.width, s.height = max(12, v.Width), max(5, v.Height)
		s.resizeDialog()
		return d, nil
	}
	cmd := s.dialogInput(msg)
	if s.extensions.dialog == nil {
		return d, tea.Quit
	}
	return d, cmd
}

func (d *startupDialog) View() tea.View {
	if d.screen.extensions.dialog == nil {
		return tea.NewView("")
	}
	return d.screen.dialogView()
}
