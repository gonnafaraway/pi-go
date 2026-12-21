package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// SystemFields retains ordered prompt sections and tool definitions for Pi
// transcripts. Restored tool descriptions do not authorize tool execution.
type SystemFields struct {
	Sections     json.RawMessage   `json:"sections,omitempty"`
	ToolsAdded   []json.RawMessage `json:"toolsAdded,omitempty"`
	ToolsRemoved []json.RawMessage `json:"toolsRemoved,omitempty"`
}

type orderedValues struct {
	keys   []string
	values map[string]json.RawMessage
}

func (v *orderedValues) set(name string, raw json.RawMessage) {
	if v.values == nil {
		v.values = make(map[string]json.RawMessage)
	}
	_, exists := v.values[name]
	if raw == nil || bytes.Equal(raw, []byte("null")) {
		if exists {
			delete(v.values, name)
			v.keys = slices.DeleteFunc(v.keys, func(k string) bool { return k == name })
		}
		return
	}
	if !exists {
		v.keys = append(v.keys, name)
	}
	v.values[name] = raw
}

func (v *orderedValues) patch(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return
	}
	for d.More() {
		key, err := d.Token()
		var value json.RawMessage
		if err != nil || d.Decode(&value) != nil {
			return
		}
		name, ok := key.(string)
		if ok {
			v.set(name, value)
		}
	}
}

func (v *orderedValues) data() json.RawMessage {
	if len(v.keys) == 0 {
		return nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range v.keys {
		if i != 0 {
			buf.WriteByte(',')
		}
		name, _ := json.Marshal(key)
		buf.Write(name)
		buf.WriteByte(':')
		buf.Write(v.values[key])
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

func (v *orderedValues) updateTools(list []json.RawMessage, remove bool) {
	for _, raw := range list {
		var ref struct{ Name string }
		if json.Unmarshal(raw, &ref) != nil || ref.Name == "" {
			continue
		}
		if remove {
			raw = nil
		}
		v.set(ref.Name, raw)
	}
}

type SystemState struct {
	content         []string
	sections, tools orderedValues
	timestamp       int64
	present         bool
}

// Apply replays additions and removals in transcript order.
func (s *SystemState) Apply(m *Message) {
	if m == nil || m.Role != "system" {
		return
	}
	if !s.present {
		s.timestamp = m.Timestamp
		s.present = true
	}
	var blocks []string
	for _, b := range m.Content {
		if b.Type == "text" {
			blocks = append(blocks, b.Text)
		}
	}
	if value := strings.Join(blocks, "\n"); value != "" {
		s.content = append(s.content, value)
	}
	if m.SystemFields != nil {
		s.sections.patch(m.Sections)
		s.tools.updateTools(m.ToolsRemoved, true)
		s.tools.updateTools(m.ToolsAdded, false)
	}
}

func (s *SystemState) Checkpoint() *Message {
	if !s.present {
		return nil
	}
	fields := &SystemFields{Sections: s.sections.data()}
	for _, name := range s.tools.keys {
		fields.ToolsAdded = append(fields.ToolsAdded, s.tools.values[name])
	}
	return &Message{
		Role:         "system",
		Timestamp:    s.timestamp,
		Content:      Text(strings.Join(s.content, "\n\n")),
		SystemFields: fields,
	}
}

func (s *SystemState) Prompt() string {
	parts := slices.Clone(s.content)
	for _, key := range s.sections.keys {
		var text string
		if json.Unmarshal(s.sections.values[key], &text) == nil && text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}
