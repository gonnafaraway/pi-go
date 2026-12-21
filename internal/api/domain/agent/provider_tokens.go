package agent

import (
	"encoding/json"
	"math"
)

// ProviderTokens estimates the input used for Pi AI's response limit. The
// compaction heuristic in EstimatedTokens intentionally uses a different ratio.
func ProviderTokens(messages []Message, system string, tools []Tool) int {
	latest := int64(math.MinInt64)
	start, used := 0, 0
	hasSystem := false
	for i := range messages {
		m := &messages[i]
		hasSystem = hasSystem || m.Role == "system"
		if m.Role == "assistant" && m.Timestamp >= latest && m.StopReason != "error" && m.StopReason != "aborted" &&
			m.Usage != nil {
			u := m.Usage
			count := u.TotalTokens
			if count == 0 {
				count = u.Input + u.Output + u.CacheRead + u.CacheWrite
			}
			if count > 0 {
				used = count
				start = i + 1
			}
		}
		latest = max(latest, m.Timestamp)
	}
	// SDK callers may supply the instructions outside the transcript.
	if start == 0 && !hasSystem {
		used += inputTokens(UTF16Len(system))
		if len(tools) > 0 {
			if raw, err := json.Marshal(tools); err == nil {
				used += inputTokens(jsonChars(raw))
			}
		}
	}
	for i := start; i < len(messages); i++ {
		m := &messages[i]
		chars := m.contentChars()
		if m.Role == "system" && m.SystemFields != nil {
			chars = m.sectionChars(chars)
			used += schemaTokens(m.ToolsAdded) + schemaTokens(m.ToolsRemoved)
		}
		used += inputTokens(chars)
	}
	return used
}

// Pi AI rounds each text block up at 3.5 UTF-16 code units per token.
func inputTokens(chars int) int { return (2*chars + 6) / 7 }

func (s *SystemFields) sectionChars(chars int) int {
	var sections map[string]string
	if len(s.Sections) != 0 && json.Unmarshal(s.Sections, &sections) == nil {
		for _, text := range sections {
			if text != "" {
				if chars > 0 {
					chars += 2
				}
				chars += UTF16Len(text)
			}
		}
	}
	return chars
}

func schemaTokens(raw []json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	chars := len(raw) + 1
	for _, schema := range raw {
		chars += jsonChars(schema)
	}
	return inputTokens(chars)
}
