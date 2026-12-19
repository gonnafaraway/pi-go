package llm

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const mistralAPI = "mistral-conversations"

type MistralOptions struct {
	Temperature     *float64
	MaxTokens       int
	ToolChoice      any
	PromptMode      string
	ReasoningEffort string
	CacheRetention  string
}

func (c Client) mistral(history []agent.Message, tools []agent.Tool, meta catalog.Model) (string, object) {
	images := slices.Contains(meta.Input, "image")
	ids := mistralIDs{}
	messages := make([]object, 0, len(history)+1)
	if c.System != "" {
		messages = append(messages, object{"role": "system", "content": c.System})
	}
	for _, m := range history {
		switch m.Role {
		case "assistant":
			same := m.Model == c.Model && m.Provider == c.Provider && m.API == mistralAPI
			if msg := ids.assistant(m.Content, same); msg != nil {
				messages = append(messages, msg)
			}
		case "toolResult":
			messages = append(messages, ids.result(m, images))
		case "system":
			if text := toolText(m.Content); text != "" {
				messages = append(messages, object{"role": "system", "content": text})
			}
		case "user":
			if content := mistralInput(m.Content, images); content != nil {
				messages = append(messages, object{"role": "user", "content": content})
			}
		}
	}
	body := object{"model": c.Model, "stream": true, "messages": messages}
	var functions []object
	for _, tool := range tools {
		fn := object{"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters, "strict": false}
		functions = append(functions, object{"type": "function", "function": fn})
	}
	if len(functions) > 0 {
		body["tools"] = functions
	}
	c.mistralSettings(body, meta)
	path := "/v1/chat/completions"
	if strings.HasSuffix(strings.TrimRight(c.BaseURL, "/"), "/v1") {
		path = "/chat/completions"
	}
	return path, body
}

func (c Client) mistralSettings(body object, meta catalog.Model) {
	opts := c.Mistral
	if opts.Temperature != nil {
		body["temperature"] = *opts.Temperature
	}
	if opts.MaxTokens > 0 {
		body["max_tokens"] = opts.MaxTokens
	}
	if opts.ToolChoice != nil {
		body["tool_choice"] = opts.ToolChoice
	}
	if c.SessionID != "" && opts.CacheRetention != "none" {
		body["prompt_cache_key"] = c.SessionID
	}
	if meta.Reasoning && opts.PromptMode == "" && opts.ReasoningEffort == "" {
		level := c.Thinking
		if level == "" {
			level = "off"
		}
		if level != "off" {
			level = catalog.ClampLevel(meta.ThinkingLevels(), level)
		}
		if meta.ThinkingLevelMap == nil {
			if level != "off" {
				opts.PromptMode = "reasoning"
			}
		} else if mapped := meta.ThinkingLevelMap[level]; mapped != nil {
			opts.ReasoningEffort = *mapped
		} else if level != "off" {
			opts.ReasoningEffort = "high"
		}
	}
	if opts.PromptMode != "" {
		body["prompt_mode"] = opts.PromptMode
	}
	if opts.ReasoningEffort != "" {
		body["reasoning_effort"] = opts.ReasoningEffort
	}
}

func mistralInput(blocks []agent.Block, images bool) any {
	var content []object
	for _, b := range blocks {
		switch b.Type {
		case "text":
			content = append(content, object{"type": "text", "text": b.Text})
		case "image":
			if images {
				content = append(content, mistralImage(b))
			}
		}
	}
	if len(content) != 0 {
		return content
	}
	if hasImages(blocks) {
		return "(image omitted: model does not support images)"
	}
	return nil
}

func mistralImage(b agent.Block) object {
	return object{"type": "image_url", "image_url": "data:" + b.MIMEType + ";base64," + b.Data}
}

func (ids mistralIDs) assistant(blocks []agent.Block, same bool) object {
	var parts, calls []object
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, object{"type": "text", "text": b.Text})
			}
		case "thinking":
			if same && strings.TrimSpace(b.Thinking) != "" {
				parts = append(
					parts,
					object{"type": "thinking", "thinking": []object{{"type": "text", "text": b.Thinking}}},
				)
			}
		case "toolCall":
			args := string(b.Arguments)
			if args == "" {
				args = "{}"
			}
			fn := object{"name": b.Name, "arguments": args}
			calls = append(calls, object{"type": "function", "function": fn, "index": 0, "id": ids.normalize(b.ID)})
		}
	}
	if len(parts) == 0 && len(calls) == 0 {
		return nil
	}
	item := object{"role": "assistant", "prefix": false}
	if len(parts) > 0 {
		item["content"] = parts
	}
	if len(calls) > 0 {
		item["tool_calls"] = calls
	}
	return item
}

func (ids mistralIDs) result(m agent.Message, images bool) object {
	text := strings.TrimSpace(toolText(m.Content))
	hasImage := hasImages(m.Content)
	switch {
	case text != "" && hasImage && !images:
		text += "\n[tool image omitted: model does not support images]"
	case text == "" && hasImage && images:
		text = "(see attached image)"
	case text == "" && hasImage:
		text = "(image omitted: model does not support images)"
	case text == "":
		text = "(no tool output)"
	}
	if m.IsError {
		text = "[tool error] " + text
	}
	content := []object{{"type": "text", "text": text}}
	for _, b := range m.Content {
		if images && b.Type == "image" {
			content = append(content, mistralImage(b))
		}
	}
	return object{"role": "tool", "tool_call_id": ids.normalize(m.ToolCallID), "name": m.ToolName, "content": content}
}

// Mistral requires nine alphanumeric characters. Preserve the same mapping
// for the assistant call and its result, including after a provider switch.
type mistralIDs map[string]string

func (ids mistralIDs) normalize(id string) string {
	seed := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, id)
	preserve := len(seed) == 9
	if seed == "" {
		seed = id
	}
	for attempt := 0; ; attempt++ {
		key := seed
		if attempt > 0 {
			key += ":" + strconv.Itoa(attempt)
		}
		if !preserve || attempt > 0 {
			key = shortID(key)
		}
		if owner, ok := ids[key]; !ok || owner == id {
			ids[key] = id
			return key
		}
	}
}

// Match Pi's shortHash over JavaScript UTF-16 code units.
func shortID(seed string) string {
	a, b := uint32(0xdeadbeef), uint32(0x41c6ce57)
	for _, v := range utf16.Encode([]rune(seed)) {
		a = (a ^ uint32(v)) * 2654435761
		b = (b ^ uint32(v)) * 1597334677
	}
	a = (a^(a>>16))*2246822507 ^ (b^(b>>13))*3266489909
	b = (b^(b>>16))*2246822507 ^ (a^(a>>13))*3266489909
	s := strconv.FormatUint(uint64(b), 36) + strconv.FormatUint(uint64(a), 36)
	return s[:min(9, len(s))]
}
