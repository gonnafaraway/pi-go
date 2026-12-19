package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func (c Client) anthropic(history []agent.Message, tools []agent.Tool) (string, object) {
	var messages []object
	for _, m := range history {
		role := m.Role
		var blocks []object
		for _, b := range m.Content {
			switch b.Type {
			case "thinking":
				if m.Role != "assistant" || m.Provider != c.Provider || m.Model != c.Model ||
					m.API != "anthropic-messages" ||
					b.ThinkingSignature == "" {
					continue
				}
				if b.Redacted {
					blocks = append(blocks, object{"type": "redacted_thinking", "data": b.ThinkingSignature})
				} else {
					blocks = append(
						blocks,
						object{"type": "thinking", "thinking": b.Thinking, "signature": b.ThinkingSignature},
					)
				}
			case "image":
				blocks = append(
					blocks,
					object{
						"type":   "image",
						"source": object{"type": "base64", "media_type": b.MIMEType, "data": b.Data},
					},
				)
			case "text":
				blocks = append(blocks, object{"type": "text", "text": b.Text})
			case "toolCall":
				blocks = append(blocks, object{"type": "tool_use", "id": b.ID, "name": b.Name, "input": b.Arguments})
			}
		}
		if role == "toolResult" {
			role = "user"
			blocks = []object{
				{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": blocks, "is_error": m.IsError},
			}
			if n := len(messages); n > 0 && messages[n-1]["role"] == "user" {
				existing, _ := messages[n-1]["content"].([]object)
				messages[n-1]["content"] = append(existing, blocks...)
				continue
			}
		}
		if len(blocks) == 0 {
			continue
		}
		messages = append(messages, object{"role": role, "content": blocks})
	}
	body := object{"model": c.Model, "system": c.System, "messages": messages, "stream": true, "max_tokens": 8192}
	meta, _ := catalog.Lookup(c.Provider, c.Model)
	if c.Thinking != "" && c.Thinking != "off" {
		if meta.Compat != nil && meta.Compat.Adaptive {
			effort := c.Thinking
			if mapped := meta.ThinkingLevelMap[effort]; mapped != nil {
				effort = *mapped
			} else if effort == "minimal" {
				effort = "low"
			} else if effort == "max" || effort == "xhigh" {
				effort = "high"
			}
			body["thinking"] = object{"type": "adaptive"}
			body["output_config"] = object{"effort": effort}
		} else {
			budget := map[string]int{"minimal": 1024, "low": 2048, "medium": 8192, "high": 16384, "xhigh": 16384, "max": 16384}[c.Thinking]
			maximum := 8192 + budget
			if meta.MaxTokens > 1024 {
				maximum = min(maximum, meta.MaxTokens)
			}
			body["max_tokens"] = maximum
			body["thinking"] = object{"type": "enabled", "budget_tokens": min(budget, maximum-1024)}
		}
	}
	var functions []object
	for _, t := range tools {
		functions = append(
			functions,
			object{"name": t.Name, "description": t.Description, "input_schema": t.Parameters},
		)
	}
	if len(functions) > 0 {
		body["tools"] = functions
	}
	return "/messages", body
}

func readAnthropic(r io.Reader, delta func(string)) ([]agent.Block, error) {
	return anthropicStream(r, delta, &agent.Message{})
}

func anthropicStream(r io.Reader, delta func(string), m *agent.Message, listeners ...*updates) ([]agent.Block, error) {
	var u *updates
	if len(listeners) > 0 {
		u = listeners[0]
	}
	var blocks []agent.Block
	var id, name, kind string
	var argumentErr error
	var value, signature strings.Builder
	err := stream(r, func(data []byte) error {
		var e struct {
			Message struct{ Usage *tokenUsage }
			Usage   *tokenUsage
			Type    string
			Block   struct{ Type, ID, Name, Text, Thinking, Signature, Data string } `json:"content_block"`
			Delta   struct {
				Text, Thinking, Signature string
				JSON                      string `json:"partial_json"`
				Stop                      string `json:"stop_reason"`
			}
			Error struct{ Message string }
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		if e.Message.Usage != nil {
			m.Usage = e.Message.Usage.normalized()
		}
		if e.Usage != nil {
			if m.Usage == nil {
				m.Usage = e.Usage.normalized()
			}
			if e.Usage.Input > 0 {
				m.Usage.Input = e.Usage.Input
			}
			if e.Usage.Read > 0 {
				m.Usage.CacheRead = e.Usage.Read
			}
			if e.Usage.Write > 0 {
				m.Usage.CacheWrite = e.Usage.Write
			}
			if e.Usage.CacheCreation.Long > 0 {
				m.Usage.CacheWrite1h = e.Usage.CacheCreation.Long
			}
			m.Usage.Output = e.Usage.Output
			m.Usage.TotalTokens = m.Usage.Input + m.Usage.Output + m.Usage.CacheRead + m.Usage.CacheWrite
		}
		if e.Usage != nil || e.Message.Usage != nil {
			u.setUsage(m.Usage)
		}
		switch e.Type {
		case "error":
			return fmt.Errorf("provider: %s", e.Error.Message)
		case "content_block_start":
			value.Reset()
			signature.Reset()
			value.WriteString(e.Block.Thinking)
			signature.WriteString(e.Block.Signature)
			if e.Block.Type == "redacted_thinking" {
				signature.WriteString(e.Block.Data)
			}
			id, name, kind = e.Block.ID, e.Block.Name, e.Block.Type
			switch kind {
			case "text":
				u.push(len(blocks), "text", e.Block.Text, "", "")
			case "thinking", "redacted_thinking":
				u.push(len(blocks), "thinking", e.Block.Thinking, "", "")
			case "tool_use":
				u.push(len(blocks), "toolcall", "", id, name)
			}
			value.WriteString(e.Block.Text)
			if e.Block.Text != "" {
				delta(e.Block.Text)
			}
		case "content_block_delta":
			if e.Delta.JSON != "" {
				u.push(len(blocks), "toolcall", e.Delta.JSON, id, name)
			}
			if e.Delta.Thinking != "" {
				u.push(len(blocks), "thinking", e.Delta.Thinking, "", "")
			}
			if e.Delta.Text != "" {
				u.push(len(blocks), "text", e.Delta.Text, "", "")
			}
			value.WriteString(e.Delta.JSON)
			value.WriteString(e.Delta.Thinking)
			signature.WriteString(e.Delta.Signature)
			if e.Delta.Text != "" {
				value.WriteString(e.Delta.Text)
				delta(e.Delta.Text)
			}
		case "content_block_stop":
			switch kind {
			case "thinking", "redacted_thinking":
				blocks = append(
					blocks,
					agent.Block{
						Type:              "thinking",
						Thinking:          value.String(),
						ThinkingSignature: signature.String(),
						Redacted:          kind == "redacted_thinking",
					},
				)
			case "text":
				blocks = append(blocks, agent.Block{Type: "text", Text: value.String()})
			case "tool_use":
				b, err := call(id, name, value.String())
				if err != nil {
					if id == "" || name == "" {
						return err
					}
					argumentErr = err
					b, _ = call(id, name, "{}")
				}
				blocks = append(blocks, b)
			}
			if u != nil && len(blocks) > 0 && len(u.partial.Content) == len(blocks) {
				u.end(len(blocks)-1, blocks[len(blocks)-1])
			}
			kind = ""
		case "message_delta":
			if e.Delta.Stop == "max_tokens" {
				m.StopReason = "length"
			}
		case "message_stop":
			if kind != "" {
				return io.ErrUnexpectedEOF
			}
			return io.EOF
		}
		return nil
	})
	if err == nil && argumentErr != nil && m.StopReason != "length" {
		return nil, argumentErr
	}
	return blocks, err
}
