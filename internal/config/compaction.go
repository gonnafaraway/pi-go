package config

import (
	"encoding/json"
	"errors"
)

type (
	TokenLimits struct{ ReserveTokens, KeepRecentTokens *int }
	modelLimits map[string]TokenLimits
)

func (l TokenLimits) valid() bool {
	for _, v := range []*int{l.ReserveTokens, l.KeepRecentTokens} {
		if v != nil && (*v < 0 || int64(*v) > 9007199254740991) {
			return false
		}
	}
	return true
}

// Merge each field independently across the user and trusted project layers.
func (m *modelLimits) UnmarshalJSON(data []byte) error {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	if *m == nil {
		*m = modelLimits{}
	}
	for name, raw := range entries {
		if string(raw) == "null" {
			return errors.New("expected a model compaction object")
		}
		current := (*m)[name]
		if err := json.Unmarshal(raw, &current); err != nil {
			return err
		}
		(*m)[name] = current
	}
	return nil
}

func (o Options) CompactionTokens(provider, id string) (int, int) {
	v := o.overrides[provider+"/"+id]
	choose := func(local, global *int, fallback int) int {
		if local != nil {
			return *local
		}
		if global != nil {
			return *global
		}
		return fallback
	}
	return choose(
			v.ReserveTokens,
			o.limits.ReserveTokens,
			16384,
		), choose(
			v.KeepRecentTokens,
			o.limits.KeepRecentTokens,
			20000,
		)
}
