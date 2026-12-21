package llm

import (
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func (c Client) completions(history []agent.Message, meta catalog.Model) (string, object) {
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
	c.completionLimits(body, meta)
	return "/chat/completions", body
}

// Only these three request keys are supported by Pi. Never turn arbitrary
// compatibility metadata into additional top-level request fields.
func (c Client) completionLimits(body object, meta catalog.Model) {
	var compat catalog.Compatibility
	if meta.Compat != nil {
		compat = *meta.Compat
	}
	if meta.MaxTokens > 0 {
		field := compat.MaxTokensField
		if field == "" && legacyTokenField(meta.Provider, meta.BaseURL) {
			field = "max_tokens"
		}
		if field != "max_tokens" {
			field = "max_completion_tokens"
		}
		body[field] = meta.MaxTokens
	}
	if !meta.Reasoning || c.Thinking == "" || c.Thinking == "off" {
		return
	}
	field := compat.ThinkingTokenBudgetField
	if field == "" && compat.SupportsThinkingTokenBudget {
		field = "thinking_token_budget"
	}
	switch field {
	case "thinking_token_budget", "thinking_budget", "thinking_budget_tokens":
		if budget := c.ThinkingBudgets.Budget(c.Thinking, meta.MaxTokens); budget > 0 {
			body[field] = budget
		}
	}
}

func legacyTokenField(provider, base string) bool {
	switch provider {
	case "deepseek",
		"moonshotai",
		"moonshotai-cn",
		"cloudflare-ai-gateway",
		"together",
		"nvidia",
		"ant-ling",
		"zai",
		"zai-coding-cn":
		return true
	}
	for _, part := range []string{"chutes.ai", "deepseek.com", "api.moonshot.", "gateway.ai.cloudflare.com", "api.together.xyz", "api.together.ai", "integrate.api.nvidia.com", "api.ant-ling.com", "api.z.ai", "open.bigmodel.cn"} {
		if strings.Contains(base, part) {
			return true
		}
	}
	return false
}
