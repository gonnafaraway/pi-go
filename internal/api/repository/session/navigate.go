package session

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func content(data json.RawMessage) ([]agent.Block, error) {
	var text string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &text); err != nil {
			return nil, err
		}
		return agent.Text(text), nil
	}
	var blocks []agent.Block
	err := json.Unmarshal(data, &blocks)
	return blocks, err
}

// project applies context edits only to the active branch and leaves the log intact.
func project(path []Entry) []Entry {
	edits := map[string]json.RawMessage{}
	for _, e := range path {
		if e.Type == "context_edit" && len(e.Replacement) > 0 {
			edits[e.TargetID] = e.Replacement
		}
	}
	for i, e := range path {
		if e.Type == "custom_message" && e.Message == nil {
			if blocks, err := content(e.Content); err == nil {
				path[i].Message = &agent.Message{Role: "custom", Content: blocks}
			}
		}
		if raw, ok := edits[e.ID]; ok && path[i].Message != nil {
			if string(raw) == "null" {
				path[i].Message = nil
				continue
			}
			if blocks, err := content(raw); err == nil {
				m := *path[i].Message
				m.Content = blocks
				path[i].Message = &m
			}
		}
	}
	return path
}

func (l *Log) entry(id string) (Entry, error) {
	i := slices.IndexFunc(l.entries, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return Entry{}, fmt.Errorf("unknown entry %q", id)
	}
	return l.entries[i], nil
}

// Navigate moves the active leaf. A selected user prompt returns to the editor.
// The next appended entry establishes the new branch on disk.
func (l *Log) Navigate(id string) (string, error) {
	e, err := l.entry(id)
	if err != nil {
		return "", err
	}
	if e.Type == "custom_message" {
		blocks, err := content(e.Content)
		if err != nil {
			return "", err
		}
		l.parent = e.Parent
		return Text(agent.Message{Content: blocks}), nil
	}
	if e.Message != nil && (e.Message.Role == "user" || e.Message.Role == "custom") {
		l.parent = e.Parent
		return Text(*e.Message), nil
	}
	l.parent = &e.ID
	return "", nil
}

func (l *Log) LabelEntry(id, label string) error {
	if _, err := l.entry(id); err != nil {
		return err
	}
	return l.appendEntry(Entry{Type: "label", TargetID: id, Label: strings.TrimSpace(label)})
}

func (l *Log) Labels() map[string]string {
	result := map[string]string{}
	for _, e := range l.entries {
		if e.Type == "label" {
			if e.Label == "" {
				delete(result, e.TargetID)
			} else {
				result[e.TargetID] = e.Label
			}
		}
	}
	return result
}
