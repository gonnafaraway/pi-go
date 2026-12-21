package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type bindings map[string][]string

func normalizeKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	var mods []string
	for {
		prefix, rest, ok := strings.Cut(key, "+")
		if !ok || rest == "" {
			break
		}
		mods = append(mods, prefix)
		key = rest
	}
	slices.Sort(mods)
	switch key {
	case "pageup":
		key = "pgup"
	case "pagedown":
		key = "pgdown"
	case "escape":
		key = "esc"
	case "return":
		key = "enter"
	}
	return strings.Join(append(mods, key), "+")
}

func loadKeys(dir string) (bindings, error) {
	b := bindings{
		"tui.input.copy": {"ctrl+c"},
		"tui.select.up":  {"up"}, "tui.select.down": {"down"},
		"tui.select.pageUp": {"pgup"}, "tui.select.pageDown": {"pgdown"},
		"tui.select.confirm": {"enter"}, "tui.select.cancel": {"esc", "ctrl+c"},
		"tui.editor.cursorLeft": {"left", "ctrl+b"}, "tui.editor.cursorRight": {"right", "ctrl+f"},
		"tui.editor.cursorWordLeft":  {"alt+left", "ctrl+left", "alt+b"},
		"tui.editor.cursorWordRight": {"alt+right", "ctrl+right", "alt+f"},
		"tui.editor.cursorLineStart": {"home", "ctrl+a"}, "tui.editor.cursorLineEnd": {"end", "ctrl+e"},
		"tui.editor.jumpForward": {"ctrl+]"}, "tui.editor.jumpBackward": {"alt+ctrl+]"},
		"tui.editor.pageUp": {"pgup", "ctrl+pgup"}, "tui.editor.pageDown": {"pgdown", "ctrl+pgdown"},
		"tui.editor.deleteCharBackward": {"backspace", "shift+backspace"},
		"tui.editor.deleteCharForward":  {"delete", "shift+delete", "ctrl+d"},
		"tui.editor.deleteWordBackward": {"ctrl+w", "alt+backspace"},
		"tui.editor.deleteWordForward":  {"alt+d", "alt+delete"},
		"tui.editor.deleteToLineStart":  {"ctrl+u"}, "tui.editor.deleteToLineEnd": {"ctrl+k"},
		"tui.editor.yank": {"ctrl+y"}, "tui.editor.yankPop": {"alt+y"}, "tui.editor.undo": {"ctrl+-"},
		"app.suspend":                   {"ctrl+z"},
		"app.clipboard.pasteImage":      {"ctrl+v"},
		"tui.altScreen.previousPrompt":  {"ctrl+shift+up", "ctrl+up"},
		"tui.altScreen.nextPrompt":      {"ctrl+shift+down", "ctrl+down"},
		"app.tree.foldOrUp":             {"ctrl+left", "alt+left"},
		"app.tree.unfoldOrDown":         {"ctrl+right", "alt+right"},
		"app.tree.editLabel":            {"shift+l"},
		"app.tree.toggleLabelTimestamp": {"shift+t"},
		"app.tree.filter.default":       {"ctrl+d"},
		"app.tree.filter.noTools":       {"ctrl+t"},
		"app.tree.filter.userOnly":      {"ctrl+u"},
		"app.tree.filter.labeledOnly":   {"ctrl+l"},
		"app.tree.filter.all":           {"ctrl+a"},
		"app.tree.filter.cycleForward":  {"ctrl+o"},
		"app.tree.filter.cycleBackward": {"ctrl+shift+o"},
		"app.models.save":               {"ctrl+s"},
		"app.models.enableAll":          {"ctrl+a"},
		"app.models.clearAll":           {"ctrl+x"},
		"app.models.toggleProvider":     {"ctrl+p"},
		"app.models.reorderUp":          {"alt+up"},
		"app.models.reorderDown":        {"alt+down"},
		"app.clear":                     {"ctrl+c"},
		"app.interrupt":                 {"esc"},
		"app.exit":                      {"ctrl+d"},
		"app.model.cycleForward":        {"ctrl+p"},
		"app.model.cycleBackward":       {"ctrl+shift+p"},
		"app.model.select":              {"ctrl+l"},
		"app.thinking.cycle":            {"shift+tab"},
		"app.thinking.toggle":           {"ctrl+t"},
		"app.editor.external":           {"ctrl+g"},
		"app.thinking.save":             {"ctrl+s"},
		"app.message.copy":              {"ctrl+x"},
		"app.tools.expand":              {"ctrl+o"},
		"app.message.dequeue":           {"alt+up"},
		"app.session.toggleNamedFilter": {"ctrl+n"},
		"app.session.rename":            {"ctrl+r"},
		"app.session.delete":            {"ctrl+d"},
		"app.session.deleteNoninvasive": {"ctrl+backspace"},
		"app.session.toggleSort":        {"ctrl+s"},
		"app.session.togglePath":        {"ctrl+p"},
		"app.session.fork":              {},
		"app.message.followUp":          {"alt+enter"},
		"app.session.resume":            {},
		"app.session.new":               {},
		"app.session.tree":              {},
		"tui.input.tab":                 {"tab"},
		"tui.input.submit":              {"enter"},
		"tui.input.newLine":             {"shift+enter", "ctrl+j"},
		"tui.editor.cursorUp":           {"up"},
		"tui.editor.cursorDown":         {"down"},
		"tui.editor.historyNext":        {},
		"tui.editor.historyPrevious":    {},
		"tui.altScreen.pageUp":          {"pgup"},
		"tui.altScreen.pageDown":        {"pgdown"},
		"tui.altScreen.lineUp":          {},
		"tui.altScreen.lineDown":        {},
		"tui.altScreen.halfPageUp":      {},
		"tui.altScreen.halfPageDown":    {},
		"tui.altScreen.top":             {"ctrl+home"},
		"tui.altScreen.bottom":          {"ctrl+end"},
		"tui.altScreen.search":          {"ctrl+shift+f"},
		"tui.altScreen.searchClose":     {"esc"},
		"tui.altScreen.searchNext": {
			"enter",
			"ctrl+g",
		},
		"tui.altScreen.searchPrevious": {"shift+enter", "ctrl+shift+g"},
	}
	if runtime.GOOS == "windows" {
		b["app.suspend"] = nil
	}
	if runtime.GOOS == "windows" || os.Getenv("WSL_DISTRO_NAME") != "" {
		b["app.clipboard.pasteImage"] = []string{"alt+v", "ctrl+v"}
		b["tui.altScreen.previousPrompt"] = []string{"ctrl+up"}
		b["tui.altScreen.nextPrompt"] = []string{"ctrl+down"}
		b["app.message.dequeue"] = append(b["app.message.dequeue"], "alt+q")
		b["app.message.followUp"] = append(b["app.message.followUp"], "ctrl+q")
		b["app.model.cycleBackward"] = append(b["app.model.cycleBackward"], "alt+p")
		b["tui.altScreen.search"] = append(b["tui.altScreen.search"], "ctrl+f")
	}
	if dir == "" {
		return b, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "keybindings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	var overrides map[string]json.RawMessage
	if err = json.Unmarshal(raw, &overrides); err != nil {
		return nil, err
	}
	for id, v := range overrides {
		if _, ok := b[id]; !ok {
			continue
		}
		var one string
		var keys []string
		if json.Unmarshal(v, &one) == nil {
			keys = []string{one}
		} else if json.Unmarshal(v, &keys) != nil {
			return nil, fmt.Errorf("invalid keys for %s", id)
		}
		for i, k := range keys {
			if strings.TrimSpace(k) == "" {
				return nil, fmt.Errorf("empty key for %s", id)
			}
			keys[i] = normalizeKey(k)
		}
		b[id] = keys
	}
	return b, nil
}

func (b bindings) action(key string, search bool) string {
	key = normalizeKey(key)
	for _, id := range []string{"tui.editor.historyPrevious", "tui.editor.historyNext"} {
		if !search && slices.Contains(b[id], key) {
			return id
		}
	}
	// Preserve deterministic priority without sorting the keymap on every keystroke.
	var selected string
	for id, keys := range b {
		if strings.HasPrefix(id, "tui.select.") || strings.HasPrefix(id, "app.models.") ||
			strings.HasPrefix(id, "app.tree.") ||
			strings.HasPrefix(id, "app.session.toggle") ||
			id == "app.thinking.save" ||
			!slices.Contains(keys, key) {
			continue
		}
		searchOnly := strings.HasPrefix(id, "tui.altScreen.search") && id != "tui.altScreen.search"
		if search == searchOnly && (selected == "" || id < selected) {
			selected = id
		}
	}
	return selected
}

func (b bindings) help() string {
	var lines []string
	for _, id := range slices.Sorted(maps.Keys(b)) {
		if len(b[id]) > 0 {
			lines = append(lines, id+"   "+strings.Join(b[id], ", "))
		}
	}
	return strings.Join(lines, "\n")
}
