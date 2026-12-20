package chat

import (
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// ModelControl configures the model used for future turns.
type ModelControl interface {
	Available() []catalog.Model
	Select(provider, id string) (catalog.Model, error)
	CycleChoices() []catalog.Selection
	SetCycleChoices([]catalog.Selection)
	Levels() []string
	SetLevel(string)
	SetRetry(bool)
}

// CycleTarget finds the next or previous model without changing credentials.
// Scoped choices can carry a thinking level specific to each model.
func CycleTarget(control ModelControl, provider, id string, direction int) (catalog.Selection, bool) {
	if choices := control.CycleChoices(); len(choices) > 0 {
		i := slices.IndexFunc(choices, func(m catalog.Selection) bool { return m.ID == id && m.Provider == provider })
		if len(choices) == 1 && i == 0 {
			return catalog.Selection{}, true
		}
		return choices[cycleIndex(i, len(choices), direction)], true
	}
	models := control.Available()
	i := slices.IndexFunc(models, func(m catalog.Model) bool { return m.ID == id && m.Provider == provider })
	if len(models) == 0 || len(models) == 1 && i == 0 {
		return catalog.Selection{}, false
	}
	m := models[cycleIndex(i, len(models), direction)]
	return catalog.Selection{Provider: m.Provider, ID: m.ID}, false
}

func cycleIndex(current, count, direction int) int {
	if direction < 0 {
		return (max(0, current) + count - 1) % count
	}
	return (current + 1) % count
}

// RestoreSelection only changes models on the active provider. Opening an
// imported transcript must not redirect future prompts to another provider.
func RestoreSelection(
	control ModelControl,
	saved, current catalog.Selection,
	keepModel, keepLevel bool,
) catalog.Selection {
	if control == nil || saved == (catalog.Selection{}) {
		return current
	}
	if !keepModel && saved.Provider == current.Provider && saved.ID != "" && saved.ID != current.ID {
		if _, err := control.Select(saved.Provider, saved.ID); err == nil {
			current.ID = saved.ID
		}
	}
	levels := control.Levels()
	if !keepLevel && slices.Contains(levels, saved.Thinking) {
		current.Thinking = saved.Thinking
	}
	if len(levels) > 0 {
		current.Thinking = catalog.ClampLevel(levels, current.Thinking)
		control.SetLevel(current.Thinking)
	}
	return current
}
