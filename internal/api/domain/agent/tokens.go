package agent

import (
	"bytes"
	"encoding/json"
	"strconv"
	"unicode/utf16"
)

// UTF16Len counts JavaScript string units without allocating an encoded copy.
func UTF16Len(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

// EstimatedTokens mirrors Pi's estimateTokens. Rounding happens once per
// message, after adding up all its text, images and tool calls.
func (m *Message) EstimatedTokens() int {
	if m.Summary != nil {
		return tokensForChars(UTF16Len(m.Summary.Summary))
	}
	if m.ShellSource != nil {
		m = m.ShellSource
	}
	chars := m.contentChars()
	if m.Role == "system" && m.SystemFields != nil {
		chars += m.promptChars()
	}
	return tokensForChars(chars)
}

func (m *Message) contentChars() int {
	var chars int
	switch m.Role {
	case "bashExecution":
		if m.ExcludeFromContext || m.ShellResult == nil {
			return 0
		}
		chars = UTF16Len(m.Command) + UTF16Len(m.Output)
	case "assistant":
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				chars += UTF16Len(b.Text)
			case "thinking":
				chars += UTF16Len(b.Thinking)
			case "toolCall":
				chars += UTF16Len(b.Name) + jsonChars(b.Arguments)
			}
		}
	case "system", "user", "custom", "toolResult":
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				chars += UTF16Len(b.Text)
			case "image":
				chars += 4800
			}
		}
	}
	return chars
}

func tokensForChars(n int) int { return (n + 3) / 4 }

func (s *SystemFields) promptChars() int {
	var sections map[string]string
	var chars int
	if len(s.Sections) != 0 && json.Unmarshal(s.Sections, &sections) == nil {
		for _, value := range sections {
			chars += UTF16Len(value)
		}
	}
	if s.ToolsAdded != nil {
		chars += 2 + max(0, len(s.ToolsAdded)-1) // brackets and commas
		for _, raw := range s.ToolsAdded {
			chars += jsonChars(raw)
		}
	}
	return chars
}

// Tool definitions and arguments arrive as raw JSON. Ignore indentation and
// count the string value of HTML escapes the same way as JSON.stringify.
func jsonChars(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var buf bytes.Buffer
	if bytes.ContainsAny(raw, " \n\r\t") && json.Compact(&buf, raw) == nil {
		raw = buf.Bytes()
	}
	n := UTF16Len(string(raw))
	if !bytes.Contains(raw, []byte(`\`)) {
		return n
	}
	for i := 0; i+1 < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] == '/' {
			n--
		}
		if raw[i] != 'u' || i+4 >= len(raw) {
			continue
		}
		value, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			continue
		}
		switch value {
		case '\b', '\t', '\n', '\f', '\r', '"', '\\':
			n -= 4
		default:
			if value >= 0x20 {
				n -= 5
			}
		}
		i += 4
	}
	return n
}
