package session

import "encoding/json"

const virtualStateEntry = "pi.virtual-model-state"

type virtualState struct {
	Provider string          `json:"provider"`
	ID       string          `json:"modelId"`
	State    json.RawMessage `json:"state"`
}

func (l *Log) SetVirtualLookup(lookup func(string, string) bool) {
	l.isVirtual = lookup
}

// VirtualState follows the current branch, including entries before compaction.
func (l *Log) VirtualState(provider, id string) json.RawMessage {
	for entry := range l.ancestors(l.parent) {
		if entry.Type != "custom" || entry.CustomType != virtualStateEntry {
			continue
		}
		var data virtualState
		if json.Unmarshal(entry.Data, &data) == nil && data.Provider == provider && data.ID == id {
			return data.State
		}
	}
	return nil
}

func (l *Log) SaveVirtualState(provider, id string, state json.RawMessage) error {
	data, err := json.Marshal(virtualState{Provider: provider, ID: id, State: state})
	if err != nil {
		return err
	}
	return l.AppendCustom(virtualStateEntry, data)
}
