// Package tui renders an interactive, full-screen Pi conversation.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/sharing"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/filesearch"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func Interactive(in *os.File, out io.Writer) bool {
	f, ok := out.(*os.File)
	return in != nil && ok && term.IsTerminal(in.Fd()) && term.IsTerminal(f.Fd()) && os.Getenv("TERM") != "dumb"
}

type finished struct {
	err        error
	compaction *agent.Compaction
}

type Resources interface {
	CommandNames() []string
	ThemeFiles() []string
}

type screen struct {
	mcpRevision             uint64
	scrollbar               scrollbar
	selection               textSelection
	themeFiles              func() []string
	hookMu                  sync.Mutex
	hookCancel              context.CancelFunc
	prompts                 []int
	pasteID                 uint64
	pasted                  []pastedImage
	extensions              extensionState
	height                  int
	edits                   editHistory
	watcher                 *themeWatcher
	paletteChanged          bool
	pendingTheme            bool
	pendingShare            *sharing.Destination
	shareCancel             context.CancelFunc
	lastEscape              time.Time
	pendingImport           string
	afterCompaction         string
	firstFollow             bool
	completion              *completion
	files                   *filesearch.FileSearch
	commandNames            func() []string
	shell                   shellRunner
	runningShell            bool
	startupErr              error
	picker                  *treePicker
	keys                    bindings
	searching, showThinking bool
	query                   string
	matches                 int
	links                   bool
	colors                  palette
	dark                    bool
	stream                  replyStream
	ctx                     context.Context
	options                 env.Options
	chat                    *chat.Chat
	log                     *session.Log
	model                   chat.ModelControl
	send                    func(tea.Msg)
	editor                  textarea.Model
	view                    viewport.Model
	transcript              strings.Builder
	fileCalls               map[string]agent.Block
	pictures                []picture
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
	models chat.ModelControl,
	shell shellRunner,
	resources Resources,
) error {
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	s := newScreen(run, o, c, log, models)
	s.shell = shell
	if resources != nil {
		s.commandNames = resources.CommandNames
		s.themeFiles = resources.ThemeFiles
	}
	if s.colors == nil && s.keys != nil && c.HasSessionHandler() && s.themeFiles != nil {
		// A selected theme can be supplied by resources_discover after startup.
		s.colors, _ = loadPalette("", "system", s.dark)
		s.status = ""
		s.pendingTheme = true
	}
	if s.colors == nil || s.keys == nil {
		return errors.New(s.status)
	}
	s.showExtensionUpdates()
	input, release := terminalInput(in)
	defer release()
	p := tea.NewProgram(s, tea.WithContext(run), tea.WithInput(input), tea.WithOutput(out))
	s.send = p.Send
	s.monitorTheme()
	_, err := p.Run()
	// The application can unload the JS runtime as soon as Run returns.
	// Dismiss a pending dialog and join its callback before that happens.
	cancel()
	s.hookMu.Lock()
	defer s.hookMu.Unlock()
	if err != nil || s.startupErr != nil {
		return errors.Join(err, s.startupErr)
	}
	return s.exitOutput(out)
}

func newScreen(ctx context.Context, o env.Options, c *chat.Chat, log *session.Log, models chat.ModelControl) *screen {
	editor := textarea.New()
	editor.Prompt = "› "
	editor.Placeholder = "Ask Pi or type /help"
	editor.ShowLineNumbers = false
	editor.CharLimit = 0
	editor.MaxWidth = 0
	editor.MaxHeight = 0
	editor.SetVirtualCursor(!o.Display.HardwareCursor)
	editor.SetHeight(3)
	view := viewport.New()
	view.FillHeight = true
	s := &screen{ctx: ctx, options: o, chat: c, log: log, model: models, editor: editor, view: view}
	s.showThinking = !o.HideThinkingBlock
	s.links = terminalLinks(o.Display.Hyperlinks)
	s.setWheelLines(o.Display.WheelLines)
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
	s.setKeys(keys)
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
	s.selection = textSelection{}
	s.transcript.Reset()
	clear(s.fileCalls)
	s.pictures = nil
	s.prompts = nil
	s.history = nil
	s.tokens = 0
	for _, m := range s.chat.History() {
		if m.Role == "user" && m.Custom == nil {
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
	return tea.Batch(
		focus,
		s.watchMCP(),
		s.sessionHook(chat.SessionEvent{Type: "session_start", Reason: "startup"}, func(chat.SessionDecision) tea.Cmd {
			if s.options.Resume {
				return s.openSessions()
			}
			if s.options.Prompt != "" {
				return s.submit(s.options.Prompt, false)
			}
			return nil
		}),
	)
}

func (s *screen) resize(w, h int) {
	s.width = max(12, w)
	width := s.width - 2*s.options.Display.OutputPadding
	if s.options.Display.Scrollbar == "always" {
		width--
	}
	s.view.SetWidth(width)
	s.selection = textSelection{}
	s.height = h
	s.layoutWidgets()
	s.resizeDialog()
	s.editor.SetWidth(s.width - 2*s.options.Display.EditorPadding)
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
	if m.Custom != nil {
		if m.Custom.Display {
			label := s.colors.style("customMessageLabel").Bold(true).Render(safe(m.Custom.Kind))
			text := s.colors.style("customMessageText").Render(safe(session.Text(m)))
			s.transcript.WriteString("\n" + label + "  " + text + "\n")
		}
		return
	}
	switch m.Role {
	case "user":
		s.prompts = append(s.prompts, s.transcript.Len()+1)
		s.transcript.WriteString(
			"\n" + s.colors.style("userMessageText").Bold(true).Render("You") + "  " + safe(session.Text(m)) + "\n",
		)
	case "assistant":
		s.rememberFiles(m.Content)
		if s.showThinking {
			for _, b := range m.Content {
				if b.Type == "thinking" && !b.Redacted && b.Thinking != "" {
					s.transcript.WriteString(
						"\n" + s.colors.style("thinkingText").Italic(true).Render(safe(b.Thinking)) + "\n",
					)
				}
			}
		}
		s.transcript.WriteString(s.finalReply(safe(session.Text(m))) + "\n")
		if m.Usage != nil {
			s.tokens += m.Usage.TotalTokens
		}
	case "toolResult":
		s.toolMessage(m)
	}
	s.showAttachments(m.Content)
}

func (s *screen) refresh(bottom bool) {
	if s.searching {
		s.highlight()
		return
	}
	// Wrapping once avoids repeatedly cutting an entire long line for
	// each visible row. Keep the original text for search and resizing.
	s.view.SoftWrap = false
	text := s.transcript.String() + s.stream.preview + s.stream.writeText
	s.view.SetContent(s.wrapTranscript(text))
	if bottom {
		s.view.GotoBottom()
	}
}

func (s *screen) event(e agent.Event) {
	bottom := s.view.AtBottom()
	switch e.Type {
	case "message_update":
		s.appendReply(e.Delta)
	case "message_start":
		if e.Message == nil || e.Message.Role != "assistant" {
			return
		}
		s.stream = replyStream{}
		s.appendReply("")
	case "message_end":
		if e.Message == nil {
			return
		}
		s.message(*e.Message)
		if e.Message.Role == "assistant" {
			s.stream = replyStream{}
		}
	default:
		s.activity(e)
		return
	}
	s.refresh(bottom)
}

func (s *screen) activity(e agent.Event) {
	switch e.Type {
	case "extension_notify":
		s.note(e.Delta)
	case "tool_execution_start":
		s.status = "Running " + safe(e.ToolName)
	case "tool_execution_update":
		if e.PartialResult != nil && len(e.PartialResult.Content) > 0 {
			text := strings.Join(strings.Fields(safe(e.PartialResult.Content[0].Text)), " ")
			s.status = ansi.Truncate("Running "+safe(e.ToolName)+" · "+text, s.width, "…")
		}
	case "auto_retry_start":
		s.status = fmt.Sprintf("Retry %d/%d in %d ms", e.Attempt, e.MaxAttempts, e.DelayMS)
	case "compaction_start":
		s.status = "Summarizing…"
	case "compaction_end":
		s.status = "Working…"
		if e.Compaction != nil {
			s.redrawCompaction(e.Compaction)
		} else if e.ErrorMessage != "" {
			s.status = safe(e.ErrorMessage)
		}
	case "tool_execution_end", "auto_retry_end":
		s.status = "Working…"
	}
}

func (s *screen) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if s.extensions.dialog != nil {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, tea.MouseWheelMsg:
			return s, s.dialogInput(msg)
		}
	}
	if s.hookCancel != nil {
		switch v := msg.(type) {
		case tea.KeyPressMsg:
			if v.Code == tea.KeyEscape || v.String() == "ctrl+c" {
				s.hookCancel()
			}
			return s, nil
		case tea.PasteMsg, tea.MouseWheelMsg:
			return s, nil
		}
	}
	switch v := msg.(type) {
	case mcpPoll:
		return s, s.publishMCP(v)
	case hookReply:
		s.hookCancel = nil
		s.syncThemeFiles()
		if s.paletteChanged {
			s.paletteChanged = false
			s.restore()
		}
		return s, v()
	case *extensionRequest:
		return s, s.receiveExtension(v)
	case withdrawDialog:
		if d := s.extensions.dialog; d != nil && d.request == v.request {
			s.extensions.dialog = nil
		}
		return s, nil
	case themeUpdate:
		if v.source != nil && s.watcher == v.source {
			s.applyPalette(v.colors)
			if s.cancel == nil && s.hookCancel == nil {
				s.restore()
			} else {
				s.paletteChanged = true
			}
		}
		return s, nil
	case branchResult:
		return s, s.completeBranch(v)
	case shareResult:
		s.shareDone(v)
		return s, nil
	case editorResult:
		s.editorDone(v)
		return s, nil
	case mcpResult:
		s.mcpDone(v)
		return s, nil
	case accountResult:
		s.accountDone(v)
		return s, nil
	case pasteResult:
		return s, s.acceptPaste(v)
	case clipboardResult:
		if v.err != nil {
			s.status = "Clipboard unavailable: " + safe(v.err.Error())
		} else {
			s.status = "Copied to clipboard"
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
		if v.err != nil || len(v.items) == 0 && v.picker.sessions == nil && s.options.Dir != "" {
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
		if s.pendingImport != "" || s.pendingShare != nil || s.shareCancel != nil {
			return s, nil
		}
		if s.picker != nil {
			if b := s.picker.browser; b != nil && b.editID != "" {
				b.label += oneLine(v.Content)
				return s, nil
			}
			if branch := s.picker.branch; branch != nil {
				if branch.editing && !s.picker.loading {
					branch.insert(v.Content)
				}
				return s, nil
			}
			if list := s.picker.sessions; list != nil && list.edit != nil {
				list.edit.insert(v.Content)
				return s, nil
			}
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
	case writePreviews:
		s.renderWrites(v)
		s.refresh(s.view.AtBottom())
		return s, nil
	case agent.Event:
		s.event(v)
		return s, nil
	case finished:
		return s, s.finishTurn(v)
	case tea.KeyPressMsg:
		if cmd, handled := s.handleKey(v); handled {
			return s, cmd
		}
	case tea.MouseWheelMsg:
		var cmd tea.Cmd
		s.view, cmd = s.view.Update(v)
		return s, cmd
	}
	var cmd tea.Cmd
	cmd = s.editInput(msg)
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		cmd = tea.Batch(cmd, s.suggest())
	}
	return s, cmd
}

func (s *screen) View() tea.View {
	v := s.renderView()
	if s.options.Display.TerminalProgress && s.cancel != nil {
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	return v
}

func (s *screen) renderView() tea.View {
	if s.extensions.dialog != nil {
		return s.dialogView()
	}
	if s.picker != nil {
		return s.treeView()
	}
	_, _, count := s.queue.State()
	if s.afterCompaction != "" {
		count++
	}
	name := ""
	if s.cancel == nil && s.hookCancel == nil {
		name = s.log.Name
	}
	title := fmt.Sprintf(" π  %s / %s   ·   %d tokens   %s", s.options.Provider, s.options.Model, s.tokens, name)
	status := s.status
	showExtensionStatus := status == "" || s.cancel != nil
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
		status += fmt.Sprintf("   ·   %d queued", count)
		if count > 0 && len(s.keys["app.message.dequeue"]) > 0 {
			status += "   ·   " + s.keys["app.message.dequeue"][0] + " edit"
		}
		status += "   ·   Esc cancel"
	}
	if s.searching {
		status = fmt.Sprintf("Search %s   ·   %d matches", s.query, s.matches)
	}
	bar := s.colors.style("accent").Bold(true).MaxWidth(s.width).MaxHeight(1).Render(safe(title))
	line := s.colors.style("borderMuted").Render(strings.Repeat("─", s.width))
	if showExtensionStatus && !s.searching {
		status = s.extensions.footer(status)
	}
	footer := s.colors.style("muted").MaxWidth(s.width).MaxHeight(1).Render(safe(status))
	return s.conversationView(bar, line, footer)
}
