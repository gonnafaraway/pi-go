package tui

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type extensionRequest struct {
	method string
	fields map[string]any
	reply  chan any
}

type withdrawDialog struct{ request *extensionRequest }

func (r *extensionRequest) text(key string) string {
	text, _ := r.fields[key].(string)
	return safe(text)
}

func (r *extensionRequest) list(key string) []string {
	values, _ := r.fields[key].([]any)
	var out []string
	for _, v := range values {
		if text, ok := v.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// Only the prompt worker waits for replies. The screen owns all inputs and
// mutations. A buffered reply also lets a late keystroke race with timeout.
func (s *screen) extensionUI(ctx context.Context, method string, fields map[string]any) any {
	if ctx.Err() != nil || s.send == nil {
		return nil
	}
	r := &extensionRequest{method: method, fields: fields}
	switch method {
	case "select", "input", "editor", "confirm":
		r.reply = make(chan any, 1)
	case "notify", "setStatus", "setWidget", "setTitle", "set_editor_text":
		s.send(r)
		return nil
	default:
		return nil
	}
	if ms, ok := fields["timeout"].(float64); ok && ms > 0 && ms <= 86400000 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(ms*float64(time.Millisecond)))
		defer cancel()
	}
	s.send(r)
	select {
	case <-ctx.Done():
		s.send(withdrawDialog{request: r})
		return nil
	case value := <-r.reply:
		return value
	}
}

type extensionWidget struct {
	below bool
	lines []string
}

type extensionState struct {
	dialog       *extensionDialog
	title        string
	status       map[string]string
	widgets      map[string]extensionWidget
	above, below []string
}

func (s *screen) receiveExtension(r *extensionRequest) tea.Cmd {
	e := &s.extensions
	switch r.method {
	case "notify":
		style := "accent"
		if r.text("notifyType") == "error" {
			style = "error"
		}
		s.transcript.WriteString("\n" + s.colors.style(style).Render(r.text("message")) + "\n")
		s.refresh(true)
	case "setTitle":
		e.title = oneLine(r.text("title"))
	case "set_editor_text":
		s.dismiss()
		s.edits.clearDraft()
		s.editor.SetValue(r.text("text"))
		s.editor.CursorEnd()
	case "setStatus":
		if e.status == nil {
			e.status = make(map[string]string)
		}
		key := r.text("statusKey")
		if value := r.text("statusText"); value != "" {
			e.status[key] = oneLine(value)
		} else {
			delete(e.status, key)
		}
	case "setWidget":
		if e.widgets == nil {
			e.widgets = make(map[string]extensionWidget)
		}
		key := r.text("widgetKey")
		lines := r.list("widgetLines")
		if len(lines) == 0 {
			delete(e.widgets, key)
		} else {
			e.widgets[key] = extensionWidget{below: r.text("widgetPlacement") == "belowEditor", lines: lines}
		}
		bottom := s.view.AtBottom()
		s.layoutWidgets()
		if bottom {
			s.view.GotoBottom()
		}
	default:
		if e.dialog != nil {
			r.reply <- nil
			return nil
		}
		return s.openDialog(r)
	}
	return nil
}

func oneLine(text string) string { return strings.Join(strings.Fields(safe(text)), " ") }

func (e *extensionState) footer(status string) string {
	if len(e.status) == 0 {
		return status
	}
	var parts []string
	for _, key := range slices.Sorted(maps.Keys(e.status)) {
		parts = append(parts, e.status[key])
	}
	return strings.Join(append(parts, status), "   ·   ")
}

// Leave space for the transcript even if an extension supplies a large widget.
func (s *screen) layoutWidgets() {
	e := &s.extensions
	e.above, e.below = nil, nil
	available := max(1, s.height-7)
	remaining := available / 2
	for _, key := range slices.Sorted(maps.Keys(e.widgets)) {
		widget := e.widgets[key]
		dest := &e.above
		if widget.below {
			dest = &e.below
		}
		for _, line := range widget.lines {
			if remaining == 0 {
				break
			}
			*dest = append(*dest, s.colors.style("muted").MaxWidth(s.width).MaxHeight(1).Render(oneLine(line)))
			remaining--
		}
	}
	s.view.SetHeight(available - len(e.above) - len(e.below))
}

func padLines(value string, padding int) string {
	if padding <= 0 {
		return value
	}
	pad := strings.Repeat(" ", padding)
	return prefixLines(value, pad, pad)
}

func (s *screen) conversationView(bar, line, footer string) tea.View {
	e := &s.extensions
	display := s.options.Display
	parts := []string{bar, padLines(s.transcriptView(), display.OutputPadding), line}
	parts = append(parts, e.above...)
	parts = append(parts, padLines(s.editor.View(), display.EditorPadding))
	parts = append(parts, e.below...)
	parts = append(parts, line, footer)
	v := tea.NewView(strings.Join(parts, "\n"))
	if cursor := s.editor.Cursor(); cursor != nil && !s.searching {
		cursor.X += display.EditorPadding
		cursor.Y += s.view.Height() + 2 + len(e.above)
		v.Cursor = cursor
	}
	v.Images = s.visiblePictures()
	v.WindowTitle = e.title
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
