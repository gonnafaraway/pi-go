package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (c Client) anthropic(history []agent.Message, tools []agent.Tool) (string, object) {
	var messages []object
	for _, m := range history {
		role := m.Role
		var blocks []object
		for _, b := range m.Content {
			switch b.Type {
			case "image":
				blocks = append(blocks, object{"type": "image", "source": object{"type": "base64", "media_type": b.MIMEType, "data": b.Data}})
			case "text":
				blocks = append(blocks, object{"type": "text", "text": b.Text})
			case "toolCall":
				blocks = append(blocks, object{"type": "tool_use", "id": b.ID, "name": b.Name, "input": b.Arguments})
			}
		}
		if role == "toolResult" {
			role = "user"
			blocks = []object{{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": blocks, "is_error": m.IsError}}
			if n := len(messages); n > 0 && messages[n-1]["role"] == "user" {
				existing, _ := messages[n-1]["content"].([]object)
				messages[n-1]["content"] = append(existing, blocks...)
				continue
			}
		}
		messages = append(messages, object{"role": role, "content": blocks})
	}
	body := object{"model": c.Model, "system": c.System, "messages": messages, "stream": true, "max_tokens": 8192}
	var functions []object
	for _, t := range tools {
		functions = append(functions, object{"name": t.Name, "description": t.Description, "input_schema": t.Parameters})
	}
	if len(functions) > 0 {
		body["tools"] = functions
	}
	return "/messages", body
}

func readAnthropic(r io.Reader, delta func(string)) ([]agent.Block, error) {
	return anthropicStream(r, delta, &agent.Message{})
}
func anthropicStream(r io.Reader, delta func(string), m *agent.Message) ([]agent.Block, error) {
	var blocks []agent.Block
	var id, name, kind string
	var value strings.Builder
	err := stream(r, func(data []byte) error {
		var e struct {
			Message struct{ Usage *tokenUsage }
			Usage   *tokenUsage
			Type    string
			Block   struct{ Type, ID, Name, Text string } `json:"content_block"`
			Delta   struct {
				Text string
				JSON string `json:"partial_json"`
				Stop string `json:"stop_reason"`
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
			m.Usage.Output = e.Usage.Output
			m.Usage.TotalTokens = m.Usage.Input + m.Usage.Output + m.Usage.CacheRead + m.Usage.CacheWrite
		}
		switch e.Type {
		case "error":
			return fmt.Errorf("provider: %s", e.Error.Message)
		case "content_block_start":
			value.Reset()
			id, name, kind = e.Block.ID, e.Block.Name, e.Block.Type
			value.WriteString(e.Block.Text)
			if e.Block.Text != "" {
				delta(e.Block.Text)
			}
		case "content_block_delta":
			value.WriteString(e.Delta.JSON)
			if e.Delta.Text != "" {
				value.WriteString(e.Delta.Text)
				delta(e.Delta.Text)
			}
		case "content_block_stop":
			switch kind {
			case "text":
				blocks = append(blocks, agent.Block{Type: "text", Text: value.String()})
			case "tool_use":
				b, err := call(id, name, value.String())
				if err != nil {
					return err
				}
				blocks = append(blocks, b)
			}
			kind = ""
		case "message_delta":
			if e.Delta.Stop == "max_tokens" {
				return fmt.Errorf("response reached token limit")
			}
		case "message_stop":
			if kind != "" {
				return io.ErrUnexpectedEOF
			}
			return io.EOF
		}
		return nil
	})
	return blocks, err
}
