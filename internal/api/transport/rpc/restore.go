package rpc

import (
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

// RestoreSelection only changes models on the active provider. Opening an
// imported transcript must not redirect future prompts to another provider.
func RestoreSelection(
	control ModelControl,
	log *session.Log,
	current env.Selection,
	keepModel, keepLevel bool,
) env.Selection {
	if control == nil || log == nil {
		return current
	}
	provider, id, level := log.Selection()
	if !keepModel && provider == current.Provider && id != "" && id != current.ID {
		if _, err := control.Select(provider, id); err == nil {
			current.ID = id
		}
	}
	levels := control.Levels()
	if !keepLevel && slices.Contains(levels, level) {
		current.Thinking = level
	}
	if len(levels) > 0 {
		current.Thinking = catalog.ClampLevel(levels, current.Thinking)
		control.SetLevel(current.Thinking)
	}
	return current
}
