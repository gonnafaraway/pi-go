package session

import "github.com/gonnafaraway/pi-go/internal/api/domain/catalog"

// Selection returns the last model and thinking level on the active path.
func (l *Log) Selection() catalog.Selection {
	var current catalog.Selection
	if l == nil {
		return current
	}
	var modelFound, levelFound, changeFound bool
	for e := range l.ancestors(l.parent) {
		switch {
		case !levelFound && e.Type == "thinking_level_change":
			current.Thinking, levelFound = e.ThinkingLevel, true
		case !changeFound && e.Type == "model_change":
			changeFound = true
			if !modelFound || l.isVirtual != nil && l.isVirtual(e.Provider, e.ModelID) {
				current.Provider, current.ID, modelFound = e.Provider, e.ModelID, true
			}
		case !modelFound && e.Type == "message":
			if m := e.Message; m != nil && m.Role == "assistant" && m.Provider != "" && m.Model != "" &&
				m.API != catalog.VirtualAPI {
				current.Provider, current.ID, modelFound = m.Provider, m.Model, true
			}
		}
		if modelFound && levelFound && (changeFound || l.isVirtual == nil) {
			break
		}
	}
	return current
}

// InitializeModel starts a new conversation even if a metadata-only file
// already has entries for a previous selection.
func (l *Log) InitializeModel(provider, id, level string) error {
	if err := l.appendEntry(Entry{Type: "model_change", Provider: provider, ModelID: id}); err != nil {
		return err
	}
	if level == "" {
		return nil
	}
	return l.appendThinking(level)
}

func (l *Log) SaveModel(provider, id, level string) error {
	current := l.Selection()
	if current.Provider != provider || current.ID != id {
		if err := l.appendEntry(Entry{Type: "model_change", Provider: provider, ModelID: id}); err != nil {
			return err
		}
	}
	if level != "" && level != current.Thinking {
		return l.appendThinking(level)
	}
	return nil
}

func (l *Log) SaveThinking(level string) error {
	if l.Selection().Thinking == level {
		return nil
	}
	return l.appendThinking(level)
}

func (l *Log) appendThinking(level string) error {
	return l.appendEntry(Entry{Type: "thinking_level_change", ThinkingLevel: level})
}
