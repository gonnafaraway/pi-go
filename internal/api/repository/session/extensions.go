package session

import (
	"encoding/json"
	"errors"
	"strings"
)

// Header returns the original session header, including unknown fields.
func (l *Log) Header() Entry {
	if l.header.Type != "" {
		return l.header
	}
	return Entry{Type: "session", Version: 3, ID: l.ID, CWD: l.cwd, ParentSession: l.parentSession}
}

// Branch returns the path to the specified entry, or to the current leaf.
func (l *Log) Branch(id string) []Entry {
	if id == "" {
		return l.branch(l.parent)
	}
	return l.branch(&id)
}

func (l *Log) FindEntry(id string) *Entry {
	e, err := l.entry(id)
	if err != nil {
		return nil
	}
	return &e
}

// AppendCustom stores extension state without adding it to the model context.
func (l *Log) AppendCustom(kind string, data json.RawMessage) error {
	if strings.TrimSpace(kind) == "" {
		return errors.New("custom entry type is required")
	}
	if len(data) > 0 && !json.Valid(data) {
		return errors.New("invalid custom entry data")
	}
	return l.appendEntry(Entry{Type: "custom", CustomType: kind, Data: data})
}
