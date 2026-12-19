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
	v := &agent.Usage{
		CacheWrite1h: u.CacheCreation.Long,
		Input:        max(0, u.Input+u.Prompt-d.Cached-d.Written),
		Output:       u.Output + u.Completion,
		CacheRead:    d.Cached + u.Read,
		CacheWrite:   d.Written + u.Write,
	}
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
				case "thinking":
					if m.Provider == c.Provider && m.Model == c.Model && m.API == c.API {
						var item reasoningItem
						if json.Unmarshal([]byte(b.ThinkingSignature), &item) == nil && item.Type == "reasoning" &&
							item.Encrypted != "" {
							input = append(
								input,
								object{
									"type":              "reasoning",
									"id":                item.ID,
									"summary":           item.Summary,
									"encrypted_content": item.Encrypted,
								},
							)
						}
					}
				case "text":
					input = append(input, object{"role": "assistant", "content": b.Text})
				case "toolCall":
					input = append(
						input,
						object{
							"type":      "function_call",
							"call_id":   b.ID,
							"name":      b.Name,
							"arguments": string(b.Arguments),
						},
					)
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
		body["reasoning"] = object{"effort": c.Thinking, "summary": "auto"}
		body["include"] = []string{"reasoning.encrypted_content"}
	}
	var defs []object
	for _, t := range tools {
		defs = append(
			defs,
			object{
				"type":        "function",
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
				"strict":      false,
			},
		)
	}
	if len(defs) > 0 {
		body["tools"] = defs
	}
	return "/responses", body
}

type responsePart struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Refusal string `json:"refusal,omitempty"`
}
type reasoningItem struct {
	Type      string         `json:"type"`
	ID        string         `json:"id"`
	Encrypted string         `json:"encrypted_content,omitempty"`
	Summary   []responsePart `json:"summary"`
	Content   []responsePart `json:"content,omitempty"`
}
type outputItem struct {
	reasoningItem
	Name, Arguments string
	CallID          string `json:"call_id"`
}

func responsesStream(r io.Reader, delta func(string), m *agent.Message, listeners ...*updates) ([]agent.Block, error) {
	var u *updates
	if len(listeners) > 0 {
		u = listeners[0]
	}
	items := map[int]outputItem{}
	partial := make(textStreams)
	thoughts := make(textStreams)
	args := make(textStreams)
	byID := map[string]int{}
	merge := func(index int, item outputItem) error {
		if item.ID != "" {
			if prev, ok := byID[item.ID]; ok {
				index = prev
			}
			byID[item.ID] = index
		}
		prev := items[index]
		if prev.ID != "" && item.ID != "" && prev.ID != item.ID ||
			prev.CallID != "" && item.CallID != "" && prev.CallID != item.CallID ||
			prev.Type != "" && item.Type != "" && prev.Type != item.Type ||
			prev.Name != "" && item.Name != "" && prev.Name != item.Name {
			return fmt.Errorf("conflicting response item at index %d", index)
		}
		if item.Type == "" {
			item.Type = prev.Type
		}
		if item.ID == "" {
			item.ID = prev.ID
		}
		if item.CallID == "" {
			item.CallID = prev.CallID
		}
		if item.Name == "" {
			item.Name = prev.Name
		}
		if item.Arguments == "" {
			item.Arguments = prev.Arguments
		}
		if item.Encrypted == "" {
			item.Encrypted = prev.Encrypted
		}
		if len(item.Summary) == 0 {
			item.Summary = prev.Summary
		}
		if len(item.Content) == 0 {
			item.Content = prev.Content
		}
		items[index] = item
		return nil
	}
	completed := false
	err := stream(r, func(data []byte) error {
		var e struct {
			Type, Delta, Message, Arguments string
			Index                           int `json:"output_index"`
			Item                            outputItem
			Response                        struct {
				ID, Model  string
				Status     string
				Incomplete struct{ Reason string } `json:"incomplete_details"`
				Output     []outputItem
				Usage      *tokenUsage
				Error      struct{ Message string }
			}
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		if e.Response.ID != "" {
			m.ResponseID = e.Response.ID
		}
		if e.Response.Model != "" {
			m.ResponseModel = e.Response.Model
		}
		if e.Type == "response.done" && m.API == codexAPI {
			e.Type = "response.completed"
			if e.Response.Status == "incomplete" {
				e.Type = "response.incomplete"
			}
		}
		switch e.Type {
		case "response.output_text.delta", "response.refusal.delta":
			u.push(e.Index, "text", e.Delta, "", "")
			partial.write(e.Index, e.Delta)
			delta(e.Delta)
		case "response.reasoning_summary_text.delta",
			"response.reasoning_text.delta",
			"response.reasoning_summary_part.done":
			if e.Type == "response.reasoning_summary_part.done" {
				e.Delta = "\n\n"
			}
			thoughts.write(e.Index, e.Delta)
			u.push(e.Index, "thinking", e.Delta, "", "")
		case "response.output_item.added":
			if err := merge(e.Index, e.Item); err != nil {
				return err
			}
			if e.Item.Type == "reasoning" {
				u.push(e.Index, "thinking", "", "", "")
			}
			if e.Item.Type == "function_call" {
				u.push(e.Index, "toolcall", "", e.Item.CallID, e.Item.Name)
			}
		case "response.function_call_arguments.delta":
			args.write(e.Index, e.Delta)
			u.push(e.Index, "toolcall", e.Delta, "", "")
		case "response.function_call_arguments.done":
			before := args.value(e.Index)
			if suffix, ok := strings.CutPrefix(e.Arguments, before); ok && suffix != "" {
				u.push(e.Index, "toolcall", suffix, "", "")
			}
			item := items[e.Index]
			item.Arguments = e.Arguments
			items[e.Index] = item
		case "response.output_item.done":
			if err := merge(e.Index, e.Item); err != nil {
				return err
			}
		case "response.failed", "error":
			return fmt.Errorf("%s: %s%s", e.Type, e.Message, e.Response.Error.Message)
		case "response.completed", "response.incomplete":
			m.RawStopReason = e.Response.Status
			if e.Type == "response.incomplete" && e.Response.Incomplete.Reason == "max_output_tokens" &&
				(e.Response.Status == "" || e.Response.Status == "incomplete") {
				m.StopReason = "length"
			} else if e.Type == "response.incomplete" ||
				e.Response.Status != "" && e.Response.Status != "completed" {
				return fmt.Errorf("response status: %s", e.Response.Status)
			}
			if e.Response.Usage != nil {
				m.Usage = e.Response.Usage.normalized()
				u.setUsage(m.Usage)
			}
			for i, b := range e.Response.Output {
				if err := merge(i, b); err != nil {
					return err
				}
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
	for i := range args {
		if items[i].Type != "function_call" {
			return nil, io.ErrUnexpectedEOF
		}
	}
	for i := range partial {
		if _, ok := items[i]; !ok {
			items[i] = outputItem{reasoningItem: reasoningItem{Type: "message"}}
		}
	}
	for i := range thoughts {
		if _, ok := items[i]; !ok {
			items[i] = outputItem{reasoningItem: reasoningItem{Type: "reasoning"}}
		}
	}
	var blocks []agent.Block
	for _, i := range slices.Sorted(maps.Keys(items)) {
		item := items[i]
		switch item.Type {
		case "reasoning":
			parts := item.Summary
			if len(parts) == 0 {
				parts = item.Content
			}
			var texts []string
			for _, part := range parts {
				texts = append(texts, part.Text)
			}
			value := strings.Join(texts, "\n\n")
			if value == "" {
				value = thoughts.value(i)
			}
			if thoughts.value(i) == "" {
				u.push(i, "thinking", value, "", "")
			}
			sig, err := json.Marshal(item.reasoningItem)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, agent.Block{Type: "thinking", Thinking: value, ThinkingSignature: string(sig)})
		case "function_call":
			if item.CallID == "" || item.Name == "" {
				return nil, io.ErrUnexpectedEOF
			}
			if m.StopReason == "length" {
				item.Arguments = "{}"
			}
			if item.Arguments == "" && args[i] != nil {
				item.Arguments = args[i].String()
			}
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
				value = partial.value(i)
			}
			if value != "" {
				if partial.value(i) == "" {
					u.push(i, "text", value, "", "")
					delta(value)
				}
				blocks = append(blocks, agent.Block{Type: "text", Text: value})
			}
		}
	}
	return blocks, nil
}
