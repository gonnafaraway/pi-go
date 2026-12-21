package tools

import (
	"errors"
	"strings"
)

func (a args) validate(name string) error {
	if a.Offset < 0 || a.Limit < 0 || a.Context < 0 || a.Context > 1000 {
		return errors.New("invalid numeric argument")
	}
	if strings.ContainsRune(a.Path, 0) {
		return errors.New("invalid path")
	}
	switch name {
	case "read", "edit", "write":
		if strings.TrimSpace(a.Path) == "" {
			return errors.New("expected a file path")
		}
	case "bash", "powershell":
		if strings.TrimSpace(a.Command) == "" || strings.ContainsRune(a.Command, 0) {
			return errors.New("expected a non-empty shell command")
		}
	}
	if name == "edit" {
		if len(a.Edits) > 0 && (a.OldText != "" || a.NewText != nil) {
			return errors.New("cannot combine edits and a single replacement")
		}
		changes := a.Edits
		if len(changes) == 0 {
			changes = []change{a.change}
		}
		for _, item := range changes {
			if item.OldText == "" || item.NewText == nil {
				return errors.New("each edit needs nonempty oldText and a newText value")
			}
		}
	}
	return nil
}
