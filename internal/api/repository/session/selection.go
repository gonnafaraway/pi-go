package session

// Selection returns the last model and thinking level on the active path.
func (l *Log) Selection() (provider, id, level string) {
	for _, e := range l.branch(l.parent) {
		switch e.Type {
		case "thinking_level_change":
			level = e.ThinkingLevel
		case "model_change":
			provider, id = e.Provider, e.ModelID
		case "message":
			if m := e.Message; m != nil && m.Role == "assistant" && m.Provider != "" && m.Model != "" {
				provider, id = m.Provider, m.Model
			}
		}
	}
	return provider, id, level
}

func (l *Log) SaveModel(provider, id, level string) error {
	current, model, thinking := l.Selection()
	if current != provider || model != id {
		if err := l.appendEntry(Entry{Type: "model_change", Provider: provider, ModelID: id}); err != nil {
			return err
		}
	}
	if level != "" && level != thinking {
		return l.SaveThinking(level)
	}
	return nil
}

func (l *Log) SaveThinking(level string) error {
	_, _, current := l.Selection()
	if current == level {
		return nil
	}
	return l.appendEntry(Entry{Type: "thinking_level_change", ThinkingLevel: level})
}
