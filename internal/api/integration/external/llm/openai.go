package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (c Client) openAI(history []agent.Message, tools []agent.Tool) (string, object) {
	messages := []object{{"role": "system", "content": c.System}}
	var images []agent.Block
	for _, m := range history {
		if m.Role != "toolResult" && len(images) > 0 {
			messages = append(messages, object{"role": "user", "content": userParts(images, false)})
			images = nil
		}
		item := object{"role": m.Role}
		var calls []object
		var text strings.Builder
		for _, b := range m.Content {
			if b.Type == "text" {
				text.WriteString(b.Text)
			}
			if b.Type == "toolCall" {
				calls = append(
					calls,
					object{
						"type":     "function",
						"id":       b.ID,
						"function": object{"name": b.Name, "arguments": string(b.Arguments)},
					},
				)
			}
		}
		item["content"] = text.String()
		if m.Role == "user" && hasImages(m.Content) {
			item["content"] = userParts(m.Content, false)
		}
		if len(calls) > 0 {
			item["tool_calls"] = calls
		}
		if m.Role == "toolResult" {
			for _, b := range m.Content {
				if b.Type == "image" {
					images = append(images, b)
				}
			}
			item["content"] = toolText(m.Content)
			item["role"] = "tool"
			item["tool_call_id"] = m.ToolCallID
		}
		messages = append(messages, item)
	}
	if len(images) > 0 {
		messages = append(messages, object{"role": "user", "content": userParts(images, false)})
	}
	body := object{"model": c.Model, "messages": messages, "stream": true}
	if c.Provider == "openai" {
		body["stream_options"] = object{"include_usage": true}
	}
	if c.Thinking != "" && c.Thinking != "off" {
		body["reasoning_effort"] = c.Thinking
	}
	var functions []object
	for _, t := range tools {
		functions = append(functions, object{"type": "function", "function": t})
	}
	if len(functions) > 0 {
		body["tools"] = functions
	}
	return "/chat/completions", body
}

type fragment struct {
	Index    int
	ID       string
	Function struct{ Name, Arguments string }
}

func readOpenAI(r io.Reader, delta func(string)) ([]agent.Block, error) {
	return completionStream(r, delta, &agent.Message{})
}

func completionStream(r io.Reader, delta func(string), m *agent.Message, listeners ...*updates) ([]agent.Block, error) {
	var u *updates
	if len(listeners) > 0 {
		u = listeners[0]
	}
	var text strings.Builder
	calls := make(map[int]fragment)
	arguments := make(textStreams)
	err := stream(r, func(data []byte) error {
		var event struct {
			Usage   *tokenUsage
			Error   *struct{ Message string }
			Choices []struct {
				Delta struct {
					Content string
					Calls   []fragment `json:"tool_calls"`
				}
				Reason string `json:"finish_reason"`
			}
		}
		if err := json.Unmarshal(data, &event); err != nil {
			return err
		}
		if event.Usage != nil {
			m.Usage = event.Usage.normalized()
		}
		if event.Error != nil {
			return fmt.Errorf("provider: %s", event.Error.Message)
		}
		if len(event.Choices) == 0 {
			return nil
		}
		choice := event.Choices[0]
		if choice.Reason == "length" {
			m.StopReason = "length"
		}
		if choice.Reason == "content_filter" {
			return fmt.Errorf("incomplete response: %s", choice.Reason)
		}
		d := choice.Delta
		if d.Content != "" {
			text.WriteString(d.Content)
			u.push(0, "text", d.Content, "", "")
			delta(d.Content)
		}
		for _, part := range d.Calls {
			f := calls[part.Index]
			f.ID += part.ID
			f.Function.Name += part.Function.Name
			f.Function.Arguments = arguments.write(part.Index, part.Function.Arguments)
			calls[part.Index] = f
			u.push(part.Index, "toolcall", part.Function.Arguments, f.ID, f.Function.Name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var blocks []agent.Block
	if text.Len() > 0 {
		blocks = agent.Text(text.String())
	}
	for i := range len(calls) {
		f := calls[i]
		if m.StopReason == "length" {
			f.Function.Arguments = "{}"
		}
		b, err := call(f.ID, f.Function.Name, f.Function.Arguments)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b)
	}
	return blocks, nil
}
