package llm

import (
	"encoding/json"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Completion providers store either a field name, Copilot's opaque value or
// OpenRouter's detail array in the session's thinkingSignature.
type opaqueReasoning struct {
	Field  string `json:"field,omitempty"`
	Opaque string `json:"reasoning_opaque"`
}

type reasoningDelta struct {
	ReasoningContent string            `json:"reasoning_content"`
	Reasoning        string            `json:"reasoning"`
	ReasoningText    string            `json:"reasoning_text"`
	Opaque           string            `json:"reasoning_opaque"`
	Details          []json.RawMessage `json:"reasoning_details"`
}

func (d reasoningDelta) value() (string, string) {
	switch {
	case d.ReasoningContent != "":
		return "reasoning_content", d.ReasoningContent
	case d.Reasoning != "":
		return "reasoning", d.Reasoning
	case d.ReasoningText != "":
		return "reasoning_text", d.ReasoningText
	default:
		return "", ""
	}
}

func validField(field string) bool {
	return field == "reasoning_content" || field == "reasoning" || field == "reasoning_text"
}

func reasoningField(provider, field string) string {
	if provider == "opencode-go" && field == "reasoning" {
		return "reasoning_content"
	}
	return field
}

type completionThinking struct {
	text      strings.Builder
	field     string
	lastField string
	opaque    string
	details   []object
	fragment  strings.Builder
}

func (s *completionThinking) accept(provider string, d reasoningDelta, u *updates) bool {
	field, value := d.value()
	if field != "" {
		s.lastField = reasoningField(provider, field)
		if s.field == "" {
			s.field = s.lastField
		}
		s.text.WriteString(value)
	}
	if d.Opaque != "" {
		s.opaque = d.Opaque
	}
	anyDetail := false
	for _, raw := range d.Details {
		var detail object
		if json.Unmarshal(raw, &detail) == nil && validDetail(detail, true) {
			s.appendDetail(detail)
			anyDetail = true
		}
	}
	if value != "" || d.Opaque != "" || anyDetail {
		u.push(0, "thinking", value, "", "")
		return true
	}
	return false
}

func validDetail(d object, streamed bool) bool {
	if v := d["id"]; v != nil {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	if v, ok := d["format"]; ok {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	if v, ok := d["index"]; ok {
		if _, ok := v.(float64); !ok {
			return false
		}
	}
	switch d["type"] {
	case "reasoning.encrypted":
		_, ok := d["data"].(string)
		return ok
	case "reasoning.summary":
		_, ok := d["summary"].(string)
		return ok
	case "reasoning.text":
		sig, ok := d["signature"].(string)
		if d["signature"] != nil && !ok {
			return false
		}
		if streamed && d["text"] == nil && sig != "" {
			d["text"] = ""
		}
		_, ok = d["text"].(string)
		return ok
	default:
		return false
	}
}

// Only adjacent deltas of the same kind and index may be concatenated.
// Encrypted payloads must retain their original boundaries.
func (s *completionThinking) appendDetail(d object) {
	var last object
	if n := len(s.details); n != 0 {
		last = s.details[n-1]
	}
	kind := d["type"].(string)
	field := strings.TrimPrefix(kind, "reasoning.")
	sameIndex := last["index"] == nil || d["index"] == nil || last["index"] == d["index"]
	if last["type"] != kind || !sameIndex || kind == "reasoning.encrypted" {
		s.details = append(s.details, d)
		s.fragment.Reset()
		if kind != "reasoning.encrypted" {
			s.fragment.WriteString(d[field].(string))
		}
		return
	}
	s.fragment.WriteString(d[field].(string))
	last[field] = s.fragment.String()
	for _, key := range []string{"id", "index", "format", "signature"} {
		if last[key] == nil || (key == "format" || key == "signature") && last[key] == "" {
			if v, ok := d[key]; ok {
				last[key] = v
			}
		}
	}
}

func (s *completionThinking) block() agent.Block {
	block := agent.Block{Type: "thinking", Thinking: s.text.String(), ThinkingSignature: s.field}
	var payload any
	switch {
	case len(s.details) > 0:
		payload = s.details
	case s.opaque != "":
		payload = opaqueReasoning{Field: s.lastField, Opaque: s.opaque}
	default:
		return block
	}
	// Both alternatives are validated JSON values originating in the response.
	encoded, _ := json.Marshal(payload)
	block.ThinkingSignature = string(encoded)
	return block
}

func readDetails(sig string) []object {
	var details []object
	if !strings.HasPrefix(sig, "[") || json.Unmarshal([]byte(sig), &details) != nil {
		return nil
	}
	for _, detail := range details {
		if !validDetail(detail, false) {
			return nil
		}
	}
	return details
}

func replayThinking(item object, m agent.Message) {
	var texts []string
	var field string
	var opaque opaqueReasoning
	var legacy []object
	for _, b := range m.Content {
		if b.Type == "toolCall" && strings.HasPrefix(b.ThoughtSignature, "{") {
			var d object
			if json.Unmarshal([]byte(b.ThoughtSignature), &d) == nil && validDetail(d, false) &&
				d["type"] == "reasoning.encrypted" && d["id"] != nil && d["id"] != "" && d["data"] != "" {
				legacy = append(legacy, d)
			}
		}
		if b.Type != "thinking" {
			continue
		}
		if b.Thinking != "" {
			texts = append(texts, b.Thinking)
		}
		sig := b.ThinkingSignature
		if details := readDetails(sig); len(details) > 0 {
			item["reasoning_details"] = details
			return
		}
		if field == "" && b.Thinking != "" && validField(sig) {
			field = sig
		}
		if strings.HasPrefix(sig, "{") {
			var candidate opaqueReasoning
			if json.Unmarshal([]byte(sig), &candidate) == nil && candidate.Opaque != "" &&
				(candidate.Field == "" || validField(candidate.Field)) {
				opaque = candidate
			}
		}
	}
	if len(legacy) > 0 {
		item["reasoning_details"] = legacy
		return
	}
	if opaque.Opaque != "" {
		item["reasoning_opaque"] = opaque.Opaque
		field = opaque.Field
	}
	if field != "" && len(texts) > 0 {
		item[reasoningField(m.Provider, field)] = strings.Join(texts, "\n")
	}
}
