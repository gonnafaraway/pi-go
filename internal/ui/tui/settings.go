package tui

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/gonnafaraway/pi-go/internal/repository/preferences"
	"github.com/gonnafaraway/pi-go/internal/service/attachment"
)

const settingsHelp = "↑↓ select   Enter change and save   Type to filter   Esc back"

type networkSettings interface {
	SetTransport(string)
	SetHTTPIdleTimeout(time.Duration)
}

func httpIdleLabel(d time.Duration) string {
	switch d {
	case 0:
		return "disabled"
	case time.Minute, 2 * time.Minute, 5 * time.Minute:
		return fmt.Sprintf("%d min", d/time.Minute)
	default:
		return fmt.Sprintf("%g sec", d.Seconds())
	}
}

func (s *screen) openSettings() {
	p := &treePicker{command: "/settings", hint: settingsHelp}
	steer, follow, _ := s.queue.State()
	add := func(id, label, value string) {
		p.rows = append(p.rows, treeRow{id, fmt.Sprintf("%-24s %s", label, value)})
	}
	toggle := func(id, label string, on bool) {
		value := "off"
		if on {
			value = "on"
		}
		add(id, label, value)
	}
	toggle("compaction.enabled", "Auto compaction", s.chat.AutoCompact())
	if s.model != nil {
		toggle("retry.enabled", "Auto retry", !s.options.NoRetry)
	}
	if _, ok := s.model.(networkSettings); ok {
		add("transport", "Transport", s.options.Transport)
		add("httpIdleTimeoutMs", "HTTP idle timeout", httpIdleLabel(s.options.HTTPIdleTimeout))
	}
	destination := s.options.SessionShareDestination
	if destination == "" {
		destination = "auto"
	}
	add("sessionShareDestination", "Share destination", destination)
	toggle("hideThinkingBlock", "Show thinking", s.showThinking)
	toggle("enableSkillCommands", "Suggest skill commands", !s.options.HideSkillCommands)
	toggle("collapseChangelog", "Collapse changelog", s.options.CollapseChangelog)
	add("steeringMode", "Steering", steer)
	add("followUpMode", "Follow-up", follow)
	add("doubleEscapeAction", "Double Escape", s.escapeAction())
	d := s.options.Display
	toggle("showHardwareCursor", "Hardware cursor", d.HardwareCursor)
	add("editorPaddingX", "Editor padding", strconv.Itoa(d.EditorPadding))
	add("outputPad", "Output padding", strconv.Itoa(d.OutputPadding))
	wheel := "auto"
	if d.WheelLines > 0 {
		wheel = strconv.Itoa(d.WheelLines)
	}
	add("fullscreenWheelScrollLines", "Wheel scroll lines", wheel)
	add("fullscreenScrollbar", "Scrollbar", d.Scrollbar)
	add("fullscreenExitOutput", "On exit", d.ExitOutput)
	toggle("fullscreenCopyOnSelect", "Copy on select", d.CopyOnSelect)
	toggle("terminal.showTerminalProgress", "Terminal progress", d.TerminalProgress)
	toggle("markdown.showLinkUrls", "Show link URLs", d.ShowLinkURLs)
	add("autocompleteMaxVisible", "Completion rows", strconv.Itoa(s.completionRows()))
	theme := s.options.Theme
	if theme == "" {
		theme = "system"
	}
	add("theme", "Theme", safe(theme))
	add("treeFilterMode", "Tree filter", treeMode(s.options.TreeFilterMode))
	toggle("images.blockImages", "Block images for models", s.options.BlockImages)
	toggle("images.autoResize", "Resize image inputs", s.options.ImagePolicy.AutoResize())
	toggle("terminal.showImages", "Show images", !s.options.HideImages)
	add("terminal.imageWidthCells", "Image width", strconv.Itoa(s.imageWidth()))
	p.visible = p.rows
	s.picker = p
}

func cycle[T comparable](value T, choices ...T) T {
	return choices[(slices.Index(choices, value)+1)%len(choices)]
}

func (s *screen) themeChoices() []string {
	choices := []string{"system", "dark", "light", "light/dark"}
	for _, file := range s.options.ThemeFiles {
		name := declaredThemeName(file)
		if name != "" && !slices.Contains(choices, name) {
			choices = append(choices, name)
		}
	}
	slices.Sort(choices[4:])
	return choices
}

func (s *screen) updateSetting(key string) {
	p := s.picker
	var value any
	var apply func()
	switch key {
	case "compaction.enabled":
		enabled := !s.chat.AutoCompact()
		value = enabled
		apply = func() { s.chat.SetCompaction(0, enabled); s.options.AutoCompact = enabled }
	case "retry.enabled":
		enabled := s.options.NoRetry
		value = enabled
		apply = func() { s.model.SetRetry(enabled); s.options.NoRetry = !enabled }
	case "transport", "httpIdleTimeoutMs":
		model, ok := s.model.(networkSettings)
		if !ok {
			return
		}
		if key == "transport" {
			next := cycle(s.options.Transport, "sse", "websocket", "websocket-cached", "auto")
			value = next
			apply = func() { s.options.Transport = next; model.SetTransport(next) }
		} else {
			next := cycle(s.options.HTTPIdleTimeout, 30*time.Second, time.Minute, 2*time.Minute, 5*time.Minute, 0)
			value = next.Milliseconds()
			apply = func() { s.options.HTTPIdleTimeout = next; model.SetHTTPIdleTimeout(next) }
		}
	case "sessionShareDestination":
		current := s.options.SessionShareDestination
		if current == "" {
			current = "auto"
		}
		next := cycle(current, "auto", "gist", "radius")
		value = next
		apply = func() { s.options.SessionShareDestination = next }
	case "enableSkillCommands":
		enabled := s.options.HideSkillCommands
		value = enabled
		apply = func() { s.options.HideSkillCommands = !enabled }
	case "collapseChangelog":
		next := !s.options.CollapseChangelog
		value = next
		apply = func() { s.options.CollapseChangelog = next }
	case "hideThinkingBlock":
		hidden := s.showThinking
		value = hidden
		apply = func() { s.options.HideThinkingBlock = hidden; s.showThinking = !hidden; s.restore() }
	case "treeFilterMode":
		mode := cycle(treeMode(s.options.TreeFilterMode), treeModes[:]...)
		value = mode
		apply = func() { s.options.TreeFilterMode = mode }
	case "images.blockImages":
		block := !s.options.BlockImages
		value = block
		apply = func() { s.options.BlockImages = block; s.chat.SetBlockImages(block) }
	case "images.autoResize":
		resize := !s.options.ImagePolicy.AutoResize()
		value = resize
		apply = func() {
			if s.options.ImagePolicy == nil {
				s.options.ImagePolicy = new(attachment.Policy)
			}
			s.options.ImagePolicy.SetAutoResize(resize)
		}
	case "terminal.showImages":
		show := s.options.HideImages
		value = show
		apply = func() { s.options.HideImages = !show; s.restore() }
	case "terminal.imageWidthCells":
		width := cycle(s.imageWidth(), 20, 40, 60, 80, 100)
		value = width
		apply = func() { s.options.ImageWidthCells = width; s.restore() }
	case "steeringMode", "followUpMode":
		steer, follow, _ := s.queue.State()
		isFollow := key == "followUpMode"
		current := steer
		if isFollow {
			current = follow
		}
		next := cycle(current, "one-at-a-time", "all")
		value = next
		apply = func() {
			_ = s.queue.SetMode(isFollow, next)
			if isFollow {
				s.options.FollowUp = next
			} else {
				s.options.Steering = next
			}
		}
	case "theme":
		theme := s.options.Theme
		if theme == "" {
			theme = "system"
		}
		next := cycle(theme, s.themeChoices()...)
		if _, err := loadPalette(themeDir(s.options), next, s.dark, s.options.ThemeFiles...); err != nil {
			p.hint = safe(err.Error())
			return
		}
		value = next
		apply = func() { s.changeTheme(next) }
	case "doubleEscapeAction":
		next := cycle(s.escapeAction(), "tree", "fork", "none")
		value = next
		apply = func() { s.options.DoubleEscapeAction = next }
	case "showHardwareCursor":
		on := !s.options.Display.HardwareCursor
		value = on
		apply = func() {
			s.options.Display.HardwareCursor = on
			s.editor.SetVirtualCursor(!on)
		}
	case "editorPaddingX":
		next := cycle(s.options.Display.EditorPadding, 0, 1, 2, 3)
		value = next
		apply = func() { s.options.Display.EditorPadding = next; s.resize(s.width, s.height) }
	case "outputPad":
		next := cycle(s.options.Display.OutputPadding, 0, 1)
		value = next
		apply = func() { s.options.Display.OutputPadding = next; s.resize(s.width, s.height) }
	case "fullscreenScrollbar":
		next := cycle(s.options.Display.Scrollbar, "auto", "always", "hidden")
		value = next
		apply = func() { s.options.Display.Scrollbar = next; s.scrollbar = scrollbar{}; s.resize(s.width, s.height) }
	case "fullscreenExitOutput":
		next := cycle(s.options.Display.ExitOutput, "transcript", "resume-hint")
		value = next
		apply = func() { s.options.Display.ExitOutput = next }
	case "fullscreenCopyOnSelect":
		on := !s.options.Display.CopyOnSelect
		value = on
		apply = func() { s.options.Display.CopyOnSelect = on }
	case "terminal.showTerminalProgress":
		on := !s.options.Display.TerminalProgress
		value = on
		apply = func() { s.options.Display.TerminalProgress = on }
	case "fullscreenWheelScrollLines":
		next := cycle(s.options.Display.WheelLines, 0, 1, 2, 3, 5, 10, 20, 50, 100)
		value = next
		if next == 0 {
			value = "auto"
		}
		apply = func() { s.setWheelLines(next) }
	case "markdown.showLinkUrls":
		on := !s.options.Display.ShowLinkURLs
		value = on
		apply = func() { s.options.Display.ShowLinkURLs = on; s.restore() }
	case "autocompleteMaxVisible":
		next := cycle(s.completionRows(), 3, 5, 7, 10, 15, 20)
		value = next
		apply = func() { s.options.AutocompleteMaxVisible = next }
	default:
		return
	}
	if err := preferences.Set(s.ctx, s.options.AgentDir, key, value); err != nil {
		p.hint = safe(err.Error())
		return
	}
	apply()
	s.openSettings()
	s.picker.query = p.query
	s.picker.filter()
	s.picker.cursor = max(0, min(p.cursor, len(s.picker.visible)-1))
}

func (s *screen) setWheelLines(lines int) {
	s.options.Display.WheelLines = lines
	if lines == 0 {
		lines = 3
	}
	s.view.MouseWheelDelta = lines
}

func (s *screen) completionRows() int {
	if s.options.AutocompleteMaxVisible <= 0 {
		return 5
	}
	return s.options.AutocompleteMaxVisible
}

func (s *screen) escapeAction() string {
	if s.options.DoubleEscapeAction == "" {
		return "tree"
	}
	return s.options.DoubleEscapeAction
}

func (s *screen) emptyEscape(now time.Time) {
	action := s.escapeAction()
	if action == "none" {
		return
	}
	if !s.lastEscape.IsZero() && now.Sub(s.lastEscape) < 500*time.Millisecond {
		s.lastEscape = time.Time{}
		s.openTree("/" + action)
		return
	}
	s.lastEscape = now
}
