// Package tui renders an interactive, full-screen Pi conversation.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	pienv "github.com/gonnafaraway/pi-go/env"
	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func Interactive(in *os.File, out io.Writer) bool {
	f, ok := out.(*os.File)
	return in != nil && ok && term.IsTerminal(in.Fd()) && term.IsTerminal(f.Fd()) && os.Getenv("TERM") != "dumb"
}

type finished struct {
	err     error
	summary string
}

type screen struct {
	lastEscape              time.Time
	pendingImport           string
	completion              *completion
	files                   *pienv.FileSearch
	commandNames            func() []string
	shell                   shellRunner
	runningShell            bool
	startupErr              error
	picker                  *treePicker
	keys                    bindings
	searching, showThinking bool
	query                   string
	matches                 int
	colors                  palette
	dark                    bool
	stream                  strings.Builder
	ctx                     context.Context
	options                 env.Options
	chat                    *chat.Chat
	log                     *session.Log
	model                   rpc.ModelControl
	send                    func(tea.Msg)
	editor                  textarea.Model
	view                    viewport.Model
	transcript              strings.Builder
	history                 []string
	index, width            int
	status, draft           string
	queue                   chat.Queue
	cancel                  context.CancelFunc
	compacting, expanded    bool
	tokens                  int
}

func Run(
	ctx context.Context,
	o env.Options,
	in io.Reader,
	out io.Writer,
	c *chat.Chat,
	log *session.Log,
	models rpc.ModelControl,
	shell shellRunner,
	names func() []string,
) error {
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	s := newScreen(run, o, c, log, models)
	s.shell = shell
	s.commandNames = names
	if s.colors == nil || s.keys == nil {
		return errors.New(s.status)
	}
	p := tea.NewProgram(s, tea.WithContext(run), tea.WithInput(in), tea.WithOutput(out))
	s.send = p.Send
	_, err := p.Run()
	return errors.Join(err, s.startupErr)
}

func newScreen(ctx context.Context, o env.Options, c *chat.Chat, log *session.Log, models rpc.ModelControl) *screen {
	editor := textarea.New()
	editor.Prompt = "› "
	editor.Placeholder = "Ask Pi or type /help"
	editor.ShowLineNumbers = false
	editor.CharLimit = 0
	editor.MaxWidth = 0
	editor.MaxHeight = 0
	editor.SetVirtualCursor(true)
	editor.SetHeight(3)
	view := viewport.New()
	view.SoftWrap = true
	view.FillHeight = true
	s := &screen{ctx: ctx, options: o, chat: c, log: log, model: models, editor: editor, view: view}
	s.showThinking = !o.HideThinkingBlock
	s.dark = terminalDark()
	colors, err := loadPalette(themeDir(o), o.Theme, s.dark, o.ThemeFiles...)
	if err != nil {
		s.status = err.Error()
	}
	s.colors = colors
	keys, keyErr := loadKeys(o.AgentDir)
	if keyErr != nil {
		s.status = keyErr.Error()
	}
	s.keys = keys
	if o.Steering != "" {
		_ = s.queue.SetMode(false, o.Steering)
	}
	if o.FollowUp != "" {
		_ = s.queue.SetMode(true, o.FollowUp)
	}
	s.resize(80, 24)
	s.restore()
	return s
}

func (s *screen) restore() {
	s.transcript.Reset()
	s.history = nil
	s.tokens = 0
	for _, m := range s.chat.History() {
		if m.Role == "user" {
			s.history = append(s.history, session.Text(m))
		}
		s.message(m)
	}
	s.index = len(s.history)
	s.refresh(true)
}

func (s *screen) Init() tea.Cmd {
	focus := s.editor.Focus()
	if strings.Contains(s.options.Theme, "/") {
		focus = tea.Batch(focus, tea.RequestBackgroundColor)
	}
	if s.options.Resume {
		return tea.Batch(focus, s.openSessions())
	}
	if s.options.Prompt != "" {
		return tea.Batch(focus, s.submit(s.options.Prompt, false))
	}
	return focus
}

func (s *screen) resize(w, h int) {
	s.width = max(12, w)
	s.view.SetWidth(s.width)
	s.view.SetHeight(max(1, h-7))
	s.editor.SetWidth(s.width)
	s.refresh(true)
}

func safe(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func (s *screen) message(m agent.Message) {
	switch m.Role {
	case "user":
		s.transcript.WriteString(
			"\n" + s.colors.style("userMessageText").Bold(true).Render("You") + "  " + safe(session.Text(m)) + "\n",
		)
	case "assistant":
		if s.showThinking {
			for _, b := range m.Content {
				if b.Type == "thinking" && !b.Redacted && b.Thinking != "" {
					s.transcript.WriteString(
						"\n" + s.colors.style("thinkingText").Italic(true).Render(safe(b.Thinking)) + "\n",
					)
				}
			}
		}
		s.transcript.WriteString(
			"\n" + s.colors.style("accent").
				Bold(true).
				Render("Pi") +
				"   " + s.colors.markdown(
				safe(session.Text(m)),
			) + "\n",
		)
		if m.Usage != nil {
			s.tokens += m.Usage.TotalTokens
		}
	case "toolResult":
		role := "success"
		label := "✓ " + m.ToolName
		if m.IsError {
			role = "error"
			label = "× " + m.ToolName
		}
		s.transcript.WriteString(s.colors.style(role).Render(safe(label)) + "\n")
		if s.expanded || m.IsError {
			s.transcript.WriteString(safe(session.Text(m)) + "\n")
		}
	}
}

func (s *screen) refresh(bottom bool) {
	if s.searching {
		s.highlight()
		return
	}
	s.view.SetContent(s.transcript.String() + s.stream.String())
	if bottom {
		s.view.GotoBottom()
	}
}

func (s *screen) event(e agent.Event) {
	bottom := s.view.AtBottom()
	switch e.Type {
	case "extension_notify":
		s.note(e.Delta)
	case "message_update":
		s.stream.WriteString(safe(e.Delta))
	case "message_start":
		if e.Message.Role == "assistant" {
			s.stream.Reset()
			s.stream.WriteString("\n" + s.colors.style("accent").Bold(true).Render("Pi") + "   ")
		}
	case "message_end":
		if e.Message.Role == "assistant" {
			s.stream.Reset()
		}
		s.message(*e.Message)
	case "tool_execution_start":
		s.status = "Running " + safe(e.ToolName)
	case "tool_execution_end":
		s.status = "Working…"
	case "auto_retry_start":
		s.status = fmt.Sprintf("Retry %d/%d in %d ms", e.Attempt, e.MaxAttempts, e.DelayMS)
	case "auto_retry_end":
		s.status = "Working…"
	case "auto_compaction_start":
		s.status = "Summarizing…"
	case "auto_compaction_end":
		s.status = "Working…"
	default:
		return
	}
	s.refresh(bottom)
}

func (s *screen) submit(text string, follow bool) tea.Cmd {
	s.dismiss()
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if s.cancel != nil {
		if isAccountCommand(text) {
			s.editor.Reset()
			s.status = "Wait for the current turn before changing accounts"
			return nil
		}
		if s.compacting {
			s.status = "Wait for compaction or press Esc"
			return nil
		}
		if err := s.queue.Add(text, follow); err != nil {
			s.status = err.Error()
			return nil
		}
		s.editor.Reset()
		s.history = append(s.history, text)
		s.index = len(s.history)
		return nil
	}
	s.editor.Reset()
	if isAccountCommand(text) {
		name, _, _ := strings.Cut(text, " ")
		if name != "/login" && name != "/logout" {
			s.status = "Use /login or /logout and choose a provider"
			return nil
		}
	}
	if cmd, handled := s.command(text); handled {
		return cmd
	}
	s.history = append(s.history, text)
	s.index = len(s.history)
	ctx, cancel := context.WithCancel(s.ctx)
	s.cancel = cancel
	s.status = "Working…"
	s.view.GotoBottom()
	images := s.options.Images
	s.options.Images = nil
	return func() tea.Msg {
		err := s.chat.PromptWithImages(ctx, text, images, func(e agent.Event) { s.send(e) }, s.queue.Next)
		return finished{err: err}
	}
}

func (s *screen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case accountResult:
		s.accountDone(v)
		return s, nil
	case clipboardResult:
		if v.err != nil {
			s.status = "Clipboard unavailable: " + safe(v.err.Error())
		} else {
			s.status = "Copied last agent message"
		}
		return s, nil
	case completionResult:
		return s, s.receiveFiles(v)
	case shellFinished:
		s.finishShell(v)
		return s, nil
	case sessionsLoaded:
		if s.picker != v.picker {
			return s, nil
		}
		v.picker.cancel()
		if v.err != nil || len(v.items) == 0 {
			s.picker = nil
			s.status = "No saved sessions"
			if v.err != nil {
				s.status = safe(v.err.Error())
			}
			if s.options.Resume {
				s.startupErr = errors.New(s.status)
				return s, tea.Quit
			}
			return s, nil
		}
		s.showSessions(v.items)
		return s, nil
	case tea.PasteMsg:
		if s.pendingImport != "" {
			return s, nil
		}
		if s.picker != nil {
			s.picker.query += safe(v.Content)
			s.picker.filter()
			return s, nil
		}
	case tea.BackgroundColorMsg:
		if v.Color != nil && strings.Contains(s.options.Theme, "/") {
			s.dark = v.IsDark()
			s.changeTheme(s.options.Theme)
		}
		return s, nil
	case tea.WindowSizeMsg:
		s.resize(v.Width, v.Height)
		return s, nil
	case agent.Event:
		s.event(v)
		return s, nil
	case finished:
		if s.stream.Len() > 0 {
			s.transcript.WriteString(s.stream.String() + "\n")
			s.stream.Reset()
			s.refresh(true)
		}
		s.cancel()
		s.cancel = nil
		s.compacting = false
		s.status = ""
		if v.err != nil {
			s.status = safe(v.err.Error())
			if errors.Is(v.err, context.Canceled) {
				s.status = "Cancelled"
			}
		} else if v.summary != "" {
			s.restore()
			s.status = "Context compacted"
		}
		if v.err == nil {
			if batch := s.queue.Next(true); len(batch) > 0 {
				return s, s.submit(strings.Join(batch, "\n"), false)
			}
		}
		return s, nil
	case tea.KeyPressMsg:
		if s.pendingImport != "" {
			path := s.pendingImport
			s.pendingImport = ""
			s.status = "Import cancelled"
			if strings.EqualFold(v.String(), "y") {
				if err := s.navigate("/import", path); err != nil {
					s.status = safe(err.Error())
				}
			}
			return s, nil
		}
		if s.picker != nil {
			cmd := s.treeKey(v)
			if s.options.Resume && s.picker == nil {
				if s.log.Path == "" {
					return s, tea.Quit
				}
				s.options.Resume = false
				if s.options.Prompt != "" {
					return s, s.submit(s.options.Prompt, false)
				}
			}
			return s, cmd
		}
		if s.searching {
			s.searchKey(v)
			return s, nil
		}
		action := s.keys.action(v.String(), false)
		if action != "app.interrupt" || s.editor.Value() != "" || s.cancel != nil {
			s.lastEscape = time.Time{}
		}
		if action == "tui.input.tab" {
			return s, s.acceptCompletion()
		}
		if c := s.completion; c != nil {
			switch action {
			case "app.interrupt":
				s.dismiss()
				return s, nil
			case "tui.editor.cursorUp", "tui.editor.cursorDown":
				if n := len(c.items); n > 0 {
					direction := 1
					if action == "tui.editor.cursorUp" {
						direction = -1
					}
					c.selected = (c.selected + n + direction) % n
				}
				return s, nil
			}
			s.dismiss()
		}
		switch action {
		case "tui.altScreen.search":
			s.searching = true
			s.query = ""
			s.highlight()
			return s, nil
		case "app.session.resume", "app.session.new", "app.session.tree", "app.model.select":
			if s.cancel == nil {
				cmd := map[string]string{"app.session.resume": "/resume", "app.session.new": "/new", "app.session.tree": "/tree", "app.model.select": "/model"}[action]
				run, _ := s.command(cmd)
				return s, run
			}
			return s, nil
		case "app.thinking.cycle":
			if s.cancel == nil && s.model != nil {
				levels := s.model.Levels()
				if len(levels) > 0 {
					_, _ = s.command("/thinking " + levels[(slices.Index(levels, s.options.Thinking)+1)%len(levels)])
				}
			}
			return s, nil
		case "app.thinking.toggle":
			if s.cancel == nil {
				s.showThinking = !s.showThinking
				s.restore()
			}
			return s, nil
		case "app.clear", "app.interrupt":
			if s.cancel != nil {
				s.cancel()
				s.queue.Clear()
				s.status = "Cancelling…"
				return s, nil
			}
			if action == "app.interrupt" && s.editor.Value() == "" {
				s.emptyEscape(time.Now())
				return s, nil
			}
			if action == "app.clear" && s.editor.Value() == "" {
				return s, tea.Quit
			}
			s.editor.Reset()
			return s, nil
		case "app.exit":
			if s.editor.Value() == "" && s.cancel == nil {
				return s, tea.Quit
			}
		case "tui.input.submit", "app.message.followUp":
			if s.runningShell {
				s.status = "Wait for the command or press Esc"
				return s, nil
			}
			if line := strings.TrimSpace(s.editor.Value()); strings.HasPrefix(line, "!") {
				return s, s.startShell(line)
			}
			return s, s.submit(s.editor.Value(), action == "app.message.followUp")
		case "tui.input.newLine":
			s.editor.InsertString("\n")
			return s, nil
		case "tui.altScreen.top":
			s.view.GotoTop()
			return s, nil
		case "tui.altScreen.bottom":
			s.view.GotoBottom()
			return s, nil
		case "tui.altScreen.lineUp":
			s.view.ScrollUp(1)
			return s, nil
		case "tui.altScreen.lineDown":
			s.view.ScrollDown(1)
			return s, nil
		case "tui.altScreen.halfPageUp":
			s.view.ScrollUp(max(1, s.view.Height()/2))
			return s, nil
		case "tui.altScreen.halfPageDown":
			s.view.ScrollDown(max(1, s.view.Height()/2))
			return s, nil
		case "tui.altScreen.pageUp":
			s.view.ScrollUp(s.view.Height())
			return s, nil
		case "tui.altScreen.pageDown":
			s.view.ScrollDown(s.view.Height())
			return s, nil
		case "app.model.cycleForward", "app.model.cycleBackward":
			if s.cancel == nil && s.model != nil {
				direction := 1
				if action == "app.model.cycleBackward" {
					direction = -1
				}
				next, _ := rpc.CycleTarget(s.model, s.options.Provider, s.options.Model, direction)
				if next.ID != "" {
					_, _ = s.command("/model " + next.Provider + "/" + next.ID)
					if s.options.Provider == next.Provider && s.options.Model == next.ID && next.Thinking != "" {
						_, _ = s.command("/thinking " + next.Thinking)
					}
				}
			}
			return s, nil
		case "app.message.copy":
			if s.editor.HasSelection() {
				return s, s.editor.CopySelection()
			}
			return s, s.copyReply()
		case "app.tools.expand":
			if s.cancel == nil {
				s.expanded = !s.expanded
				s.restore()
			}
			return s, nil
		case "tui.editor.cursorUp", "tui.editor.cursorDown", "tui.editor.historyNext", "tui.editor.historyPrevious":
			if (strings.HasPrefix(action, "tui.editor.history") || s.editor.LineCount() <= 1) && len(s.history) > 0 {
				if s.index == len(s.history) {
					s.draft = s.editor.Value()
				}
				if action == "tui.editor.cursorUp" || action == "tui.editor.historyPrevious" {
					s.index = max(0, s.index-1)
				} else {
					s.index = min(len(s.history), s.index+1)
				}
				value := s.draft
				if s.index < len(s.history) {
					value = s.history[s.index]
				}
				s.editor.SetValue(value)
				s.editor.CursorEnd()
				return s, nil
			}
		}
	case tea.MouseWheelMsg:
		var cmd tea.Cmd
		s.view, cmd = s.view.Update(v)
		return s, cmd
	}
	var cmd tea.Cmd
	s.editor, cmd = s.editor.Update(msg)
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		cmd = tea.Batch(cmd, s.suggest())
	}
	return s, cmd
}

func (s *screen) View() tea.View {
	if s.picker != nil {
		return s.treeView()
	}
	_, _, count := s.queue.State()
	title := fmt.Sprintf(" π  %s / %s   ·   %d tokens   %s", s.options.Provider, s.options.Model, s.tokens, s.log.Name)
	status := s.status
	if status == "" {
		status = strings.Join(
			s.keys["tui.input.submit"],
			"/",
		) + " send   " + strings.Join(
			s.keys["tui.input.newLine"],
			"/",
		) + " newline   /hotkeys   /help"
	}
	if s.cancel != nil {
		status += fmt.Sprintf("   ·   %d queued   ·   Esc cancel", count)
	}
	if s.searching {
		status = fmt.Sprintf("Search %s   ·   %d matches", s.query, s.matches)
	}
	bar := s.colors.style("accent").Bold(true).MaxWidth(s.width).Render(safe(title))
	line := s.colors.style("borderMuted").Render(strings.Repeat("─", s.width))
	footer := s.colors.style("muted").MaxWidth(s.width).MaxHeight(1).Render(safe(status))
	v := tea.NewView(strings.Join([]string{bar, s.transcriptView(), line, s.editor.View(), line, footer}, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
