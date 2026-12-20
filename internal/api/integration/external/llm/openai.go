package llm

import (
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func (c Client) completions(history []agent.Message, tools []agent.Tool, meta catalog.Model) (string, object) {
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
		if m.Role == "assistant" {
			if m.Provider == c.Provider && m.Model == c.Model && m.API == "openai-completions" {
				replayThinking(item, m)
			}
			if meta.Reasoning && meta.Compat != nil && meta.Compat.RequireReasoningContent &&
				item["reasoning_content"] == nil {
				item["reasoning_content"] = ""
			}
			if text.Len() == 0 && len(calls) == 0 {
				continue
			}
		}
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
	completionSettings(body, meta, c.Thinking)
	var functions []object
	for _, t := range tools {
		fn := object{"name": t.Name, "description": t.Description, "parameters": t.Parameters}
		functions = append(functions, object{"type": "function", "function": fn})
	}
	if len(functions) > 0 {
		body["tools"] = functions
	}
	return "/chat/completions", body
}
