package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type extensionDialog struct {
	request  *extensionRequest
	options  []string
	selected int
	input    textarea.Model
	details  viewport.Model
}

func (s *screen) openDialog(r *extensionRequest) tea.Cmd {
	d := &extensionDialog{request: r}
	s.extensions.dialog = d
	switch r.method {
	case "confirm":
		d.details = viewport.New()
	case "select":
		d.options = r.list("options")
		if len(d.options) == 0 {
			return s.answerDialog(nil)
		}
	case "editor", "input":
		d.input = textarea.New()
		d.input.Prompt = "› "
		d.input.CharLimit = 0
		d.input.MaxWidth = 0
		d.input.MaxHeight = 0
		d.input.ShowLineNumbers = false
		d.input.SetVirtualCursor(true)
		d.input.KeyMap = s.editor.KeyMap
		d.input.Placeholder = oneLine(r.text("placeholder"))
		d.input.SetValue(r.text("prefill"))
		d.input.CursorEnd()
	}
	s.resizeDialog()
	if r.method == "editor" || r.method == "input" {
		return d.input.Focus()
	}
	return nil
}

func (s *screen) resizeDialog() {
	d := s.extensions.dialog
	if d == nil {
		return
	}
	switch d.request.method {
	case "editor", "input":
		d.input.SetWidth(s.width)
		height := 1
		if d.request.method == "editor" {
			height = max(1, s.height-4)
		}
		d.input.SetHeight(height)
	case "confirm":
		d.details.SetWidth(s.width)
		d.details.SetHeight(max(1, s.height-4))
		d.details.SetContent(ansi.Hardwrap(d.request.text("message"), s.width, true))
	}
}

func (s *screen) answerDialog(value any) tea.Cmd {
	d := s.extensions.dialog
	s.extensions.dialog = nil
	d.request.reply <- value
	return nil
}

func (s *screen) dialogInput(msg tea.Msg) tea.Cmd {
	d := s.extensions.dialog
	method := d.request.method
	if v, ok := msg.(tea.KeyPressMsg); ok {
		selection := s.keys.selection(v.String())
		if selection == "esc" {
			return s.answerDialog(nil)
		}
		switch method {
		case "confirm":
			switch strings.ToLower(selection) {
			case "y", "enter":
				return s.answerDialog(true)
			case "n":
				return s.answerDialog(false)
			}
		case "select":
			step := max(1, s.height-4)
			switch selection {
			case "up":
				d.selected--
			case "down":
				d.selected++
			case "pgup":
				d.selected -= step
			case "pgdown":
				d.selected += step
			case "enter":
				return s.answerDialog(d.options[d.selected])
			}
			d.selected = min(len(d.options)-1, max(0, d.selected))
			return nil
		default:
			name := normalizeKey(v.String())
			if slices.Contains(s.keys["tui.input.submit"], name) {
				return s.answerDialog(d.input.Value())
			}
			if slices.Contains(s.keys["tui.input.newLine"], name) {
				if method == "editor" {
					d.input.InsertString("\n")
				}
				return nil
			}
		}
	}
	var cmd tea.Cmd
	switch method {
	case "confirm":
		d.details, cmd = d.details.Update(msg)
	case "editor", "input":
		if paste, ok := msg.(tea.PasteMsg); ok {
			text := safe(paste.Content)
			if method == "input" {
				text = strings.ReplaceAll(text, "\n", " ")
			}
			d.input.InsertString(text)
			return nil
		}
		d.input, cmd = d.input.Update(msg)
	}
	return cmd
}

func (s *screen) dialogView() tea.View {
	d := s.extensions.dialog
	style := s.colors.style("accent").Bold(true).MaxWidth(s.width).MaxHeight(1)
	lines := []string{style.Render(oneLine(d.request.text("title"))), ""}
	submit := strings.Join(s.keys["tui.select.confirm"], "/")
	cancel := strings.Join(s.keys["tui.select.cancel"], "/")
	hint := submit + " select"
	switch d.request.method {
	case "select":
		n := min(len(d.options), max(1, s.height-4))
		start := max(0, d.selected-n+1)
		for i, item := range d.options[start : start+n] {
			label := "  " + oneLine(item)
			if start+i == d.selected {
				label = style.Render("› " + oneLine(item))
			}
			lines = append(lines, ansi.Truncate(label, s.width, "…"))
		}
	case "confirm":
		lines = append(lines, d.details.View())
		hint = "y/" + submit + " confirm   n decline"
	default:
		lines = append(lines, d.input.View())
		hint = strings.Join(s.keys["tui.input.submit"], "/") + " submit"
		if d.request.method == "editor" {
			hint += "   " + strings.Join(s.keys["tui.input.newLine"], "/") + " newline"
		}
	}
	lines = append(
		lines,
		"",
		s.colors.style("muted").MaxWidth(s.width).MaxHeight(1).Render(hint+"   "+cancel+" cancel"),
	)
	v := tea.NewView(strings.Join(lines, "\n"))
	v.WindowTitle = s.extensions.title
	v.AltScreen = true
	return v
}
