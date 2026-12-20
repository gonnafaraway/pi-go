package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
)

func (b bindings) selection(raw string) string {
	name := normalizeKey(raw)
	for _, pair := range [][2]string{{"cancel", "esc"}, {"confirm", "enter"}, {"up", "up"}, {"down", "down"}, {"pageUp", "pgup"}, {"pageDown", "pgdown"}} {
		if slices.Contains(b["tui.select."+pair[0]], name) {
			return pair[1]
		}
	}
	switch name {
	case "up", "down", "pgup", "pgdown", "enter", "esc", "ctrl+c":
		return ""
	}
	return name
}

func (s *screen) setKeys(keys bindings) {
	s.keys = keys
	bind := func(name string) key.Binding {
		keys := slices.Clone(keys["tui.editor."+name])
		for i, name := range keys {
			keys[i] = strings.Replace(name, "alt+ctrl+", "ctrl+alt+", 1)
		}
		return key.NewBinding(key.WithKeys(keys...))
	}
	k := &s.editor.KeyMap
	k.CharacterBackward = bind("cursorLeft")
	k.CharacterForward = bind("cursorRight")
	k.WordBackward = bind("cursorWordLeft")
	k.WordForward = bind("cursorWordRight")
	k.LinePrevious = bind("cursorUp")
	k.LineNext = bind("cursorDown")
	k.LineStart = bind("cursorLineStart")
	k.LineEnd = bind("cursorLineEnd")
	k.PageUp = bind("pageUp")
	k.PageDown = bind("pageDown")
	k.DeleteCharacterBackward = bind("deleteCharBackward")
	k.DeleteCharacterForward = bind("deleteCharForward")
	k.DeleteWordBackward = bind("deleteWordBackward")
	k.DeleteWordForward = bind("deleteWordForward")
	k.DeleteBeforeCursor = bind("deleteToLineStart")
	k.DeleteAfterCursor = bind("deleteToLineEnd")
	// The application handles submission, inserting newlines and copying.
	k.Paste = key.Binding{}
	k.InsertNewline = key.Binding{}
	k.CopySelection = key.Binding{}
}
