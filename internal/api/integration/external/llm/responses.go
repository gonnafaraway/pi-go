package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type details struct {
	Cached  int `json:"cached_tokens"`
	Written int `json:"cache_write_tokens"`
}
type tokenUsage struct {
	CacheCreation struct {
		Long int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	Input         int     `json:"input_tokens"`
	Output        int     `json:"output_tokens"`
	Prompt        int     `json:"prompt_tokens"`
	Completion    int     `json:"completion_tokens"`
	InputDetails  details `json:"input_tokens_details"`
	PromptDetails details `json:"prompt_tokens_details"`
	Read          int     `json:"cache_read_input_tokens"`
	Write         int     `json:"cache_creation_input_tokens"`
}

func (u tokenUsage) normalized() *agent.Usage {
	d := u.InputDetails
	if u.Prompt != 0 {
		d = u.PromptDetails
	}
	v := &agent.Usage{CacheWrite1h: u.CacheCreation.Long, Input: max(0, u.Input+u.Prompt-d.Cached-d.Written), Output: u.Output + u.Completion, CacheRead: d.Cached + u.Read, CacheWrite: d.Written + u.Write}
	v.TotalTokens = v.Input + v.Output + v.CacheRead + v.CacheWrite
	return v
}

func toolText(blocks []agent.Block) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func hasImages(blocks []agent.Block) bool {
	return slices.ContainsFunc(blocks, func(b agent.Block) bool { return b.Type == "image" })
}

func userParts(blocks []agent.Block, responses bool) []object {
	var parts []object
	for _, b := range blocks {
		switch b.Type {
		case "text":
			kind := "text"
			if responses {
				kind = "input_text"
			}
			parts = append(parts, object{"type": kind, "text": b.Text})
		case "image":
			url := "data:" + b.MIMEType + ";base64," + b.Data
			if responses {
				parts = append(parts, object{"type": "input_image", "image_url": url, "detail": "auto"})
			} else {
				parts = append(parts, object{"type": "image_url", "image_url": object{"url": url}})
			}
		}
	}
	return parts
}

func (c Client) responses(history []agent.Message, tools []agent.Tool) (string, object) {
	input := []object{}
	for _, m := range history {
		switch m.Role {
		case "user":
			input = append(input, object{"role": "user", "content": userParts(m.Content, true)})
		case "assistant":
			for _, b := range m.Content {
				switch b.Type {
				case "text":
					input = append(input, object{"role": "assistant", "content": b.Text})
				case "toolCall":
					input = append(input, object{"type": "function_call", "call_id": b.ID, "name": b.Name, "arguments": string(b.Arguments)})
				}
			}
		case "toolResult":
			var output any = toolText(m.Content)
			if hasImages(m.Content) {
				output = userParts(m.Content, true)
			}
			input = append(input, object{"type": "function_call_output", "call_id": m.ToolCallID, "output": output})
		}
	}
	body := object{"model": c.Model, "input": input, "instructions": c.System, "stream": true, "store": false}
	if c.Thinking != "" && c.Thinking != "off" {
		body["reasoning"] = object{"effort": c.Thinking}
	}
	var defs []object
	for _, t := range tools {
		defs = append(defs, object{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Parameters, "strict": false})
	}
	if len(defs) > 0 {
		body["tools"] = defs
	}
	return "/responses", body
}

type outputItem struct {
	Type, Name, Arguments string
	CallID                string `json:"call_id"`
	Content               []struct{ Type, Text, Refusal string }
}

func responsesStream(r io.Reader, delta func(string), m *agent.Message, listeners ...*updates) ([]agent.Block, error) {
	var u *updates
	if len(listeners) > 0 {
		u = listeners[0]
	}
	items := map[int]outputItem{}
	partial := map[int]string{}
	completed := false
	err := stream(r, func(data []byte) error {
		var e struct {
			Type, Delta, Message string
			Index                int `json:"output_index"`
			Item                 outputItem
			Response             struct {
				Status string
				Output []outputItem
				Usage  *tokenUsage
				Error  struct{ Message string }
			}
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		switch e.Type {
		case "response.output_text.delta", "response.refusal.delta":
			u.push(e.Index, "text", e.Delta, "", "")
			partial[e.Index] += e.Delta
			delta(e.Delta)
		case "response.output_item.added":
			if e.Item.Type == "function_call" {
				u.push(e.Index, "toolcall", "", e.Item.CallID, e.Item.Name)
			}
		case "response.function_call_arguments.delta":
			u.push(e.Index, "toolcall", e.Delta, "", "")
		case "response.output_item.done":
			items[e.Index] = e.Item
		case "response.failed", "response.incomplete", "error":
			return fmt.Errorf("%s: %s%s", e.Type, e.Message, e.Response.Error.Message)
		case "response.completed":
			if e.Response.Status != "" && e.Response.Status != "completed" {
				return fmt.Errorf("response status: %s", e.Response.Status)
			}
			if e.Response.Usage != nil {
				m.Usage = e.Response.Usage.normalized()
			}
			for i, b := range e.Response.Output {
				items[i] = b
			}
			completed = true
			return io.EOF
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !completed {
		return nil, io.ErrUnexpectedEOF
	}
	for i := range partial {
		if _, ok := items[i]; !ok {
			items[i] = outputItem{Type: "message"}
		}
	}
	var blocks []agent.Block
	for _, i := range slices.Sorted(maps.Keys(items)) {
		item := items[i]
		switch item.Type {
		case "function_call":
			if item.Arguments == "" {
				return nil, io.ErrUnexpectedEOF
			}
			b, err := call(item.CallID, item.Name, item.Arguments)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, b)
		case "message":
			var text strings.Builder
			for _, part := range item.Content {
				text.WriteString(part.Text)
				text.WriteString(part.Refusal)
			}
			value := text.String()
			if value == "" {
				value = partial[i]
			}
			if value != "" {
				if partial[i] == "" {
					u.push(i, "text", value, "", "")
					delta(value)
				}
				blocks = append(blocks, agent.Block{Type: "text", Text: value})
			}
		}
	}
	return blocks, nil
}
