package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ChatOverride holds validated metadata from models.json. The allowlist keeps
// routing, identity and credentials out of the model projection. Keeping the
// field presence also preserves explicit false, zero prices and null levels.
type ChatOverride struct {
	Name         string
	patch        []byte
	replaceTiers bool
}

func (o *ChatOverride) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return errors.New("expected a model override object")
	}
	for key, value := range fields {
		switch key {
		case "name",
			"reasoning",
			"thinkingLevelMap",
			"input",
			"inputLimits",
			"cost",
			"contextWindow",
			"maxTokens",
			"compat":
			if string(value) == "null" {
				return fmt.Errorf("invalid null model override %q", key)
			}
		default:
			delete(fields, key)
		}
	}
	if len(fields) == 0 {
		*o = ChatOverride{}
		return nil
	}
	patch, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	var model Model
	if err := json.Unmarshal(patch, &model); err != nil {
		return err
	}
	if fields["maxTokens"] != nil && model.MaxTokens <= 0 ||
		fields["contextWindow"] != nil && model.ContextWindow <= 0 {
		return errors.New("model override token limits must be positive")
	}
	if fields["name"] != nil && model.Name == "" {
		return errors.New("empty model override name")
	}
	*o = ChatOverride{Name: model.Name, patch: patch, replaceTiers: model.Cost.Tiers != nil}
	return nil
}

// Apply merges nested objects against the current catalog entry. A refreshed
// model can inherit new fields without rewriting the profile.
func (o ChatOverride) Apply(m Model) Model {
	if len(o.patch) == 0 {
		return m
	}
	out := m.clone()
	if o.replaceTiers {
		out.Cost.Tiers = nil
	}
	if err := json.Unmarshal(o.patch, &out); err != nil {
		// Both the validation above and this decode use Model.
		return m
	}
	return out
}
