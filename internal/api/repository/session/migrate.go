package session

import (
	"encoding/json"
	"fmt"
)

// upgrade mirrors Pi v1 -> v2 parent links and v2 -> v3 custom messages.
// Keep unknown extension fields intact when transforming a legacy record.
func (l *Log) upgrade(e *Entry, version int) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(e.raw, &fields); err != nil {
		return err
	}
	if version < 2 {
		e.ID = fmt.Sprintf("%08x", len(l.entries)+1)
		e.Parent = l.parent
		fields["id"], _ = json.Marshal(e.ID)
		fields["parentId"], _ = json.Marshal(e.Parent)
		if raw := fields["firstKeptEntryIndex"]; e.Type == "compaction" && raw != nil {
			var index int
			if err := json.Unmarshal(raw, &index); err != nil || index < 1 || index > len(l.entries) {
				return fmt.Errorf("invalid compaction index %s", raw)
			}
			e.FirstKept = l.entries[index-1].ID
			fields["firstKeptEntryId"], _ = json.Marshal(e.FirstKept)
			delete(fields, "firstKeptEntryIndex")
		}
	}
	if e.Message != nil && e.Message.Role == "hookMessage" {
		var msg map[string]json.RawMessage
		if err := json.Unmarshal(fields["message"], &msg); err != nil {
			return err
		}
		e.Message.Role = "custom"
		msg["role"] = json.RawMessage(`"custom"`)
		fields["message"], _ = json.Marshal(msg)
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	e.raw = data
	return nil
}

// materialize creates a v3 sibling only when a legacy session is modified.
// Opening a transcript for display or export never changes the source file.
func (l *Log) materialize() error {
	next, err := l.New(l.Path)
	if err != nil {
		return err
	}
	for _, e := range l.entries {
		if err := next.appendEntry(e); err != nil {
			return err
		}
	}
	*l = *next
	return nil
}
