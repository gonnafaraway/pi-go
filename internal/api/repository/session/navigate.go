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

// contextBranch selects only entries contributing to model history. Retain
// references to immutable log entries and copy just the edited messages.
func (l *Log) contextBranch() ([]*Entry, *Entry) {
	path := l.branchRefs(l.parent)
	var checkpoint *Entry
	for i := len(path) - 1; i >= 0; i-- {
		e := path[i]
		if e.Type != "compaction" {
			continue
		}
		checkpoint = e
		start := i
		for j := 0; j < i; j++ {
			if path[j].ID == e.FirstKept {
				start = j
				break
			}
		}
		retained := slices.DeleteFunc(
			path[start:i:i],
			func(e *Entry) bool { return e.Type == "message" && e.Message != nil && e.Message.Role == "system" },
		)
		path = append(retained, path[i+1:]...)
		break
	}
	edits := contextEdits(path)
	if checkpoint != nil && string(edits[checkpoint.ID]) == "null" {
		checkpoint = nil
	}
	return projectEntries(path, edits, false), checkpoint
}

func contextEdits(path []*Entry) map[string]json.RawMessage {
	edits := make(map[string]json.RawMessage)
	for _, e := range path {
		if e.Type == "context_edit" && len(e.Replacement) > 0 {
			replacement := e.Replacement
			// Pi v3 wraps replacement content in an object. Older pi-go logs
			// stored the string or block array directly.
			if replacement[0] == '{' {
				var edit struct{ Content json.RawMessage }
				if json.Unmarshal(replacement, &edit) != nil || len(edit.Content) == 0 {
					continue
				}
				replacement = edit.Content
			}
			edits[e.TargetID] = replacement
		}
	}
	return edits
}

func projectEntries(path []*Entry, edits map[string]json.RawMessage, includeCompaction bool) []*Entry {
	result := path[:0]
	for _, e := range path {
		if string(edits[e.ID]) == "null" || e.Type == "branch_summary" && e.Summary == "" {
			continue
		}
		if e.Type == "branch_summary" || includeCompaction && e.Type == "compaction" {
			result = append(result, e)
			continue
		}
		if e.Type == "custom_message" && e.Message == nil {
			if blocks, err := content(e.Content); err == nil {
				copyEntry := *e
				copyEntry.Message = &agent.Message{
					Role:    "custom",
					Content: blocks,
					Custom:  &agent.CustomMessage{Kind: e.CustomType, Display: e.Display != nil && *e.Display},
				}
				e = &copyEntry
			}
		}
		if e.Message == nil {
			continue
		}
		if e.Message.Role == "bashExecution" && (e.Message.ExcludeFromContext || e.Message.ShellResult == nil) {
			continue
		}
		if raw, ok := edits[e.ID]; ok &&
			(e.Message.Role == "user" || e.Message.Role == "assistant" || e.Message.Role == "toolResult" || e.Message.Role == "custom") {
			if blocks, err := content(raw); err == nil {
				m := *e.Message
				m.Content = blocks
				updated := *e
				updated.Message = &m
				e = &updated
			}
		}
		result = append(result, e)
	}
	return result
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
