package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const interactionsAPI = "google-interactions"

type InteractionsOptions struct {
	MaxTokens  int
	ToolChoice any
}

func (c Client) interactions(history []agent.Message, tools []agent.Tool, meta catalog.Model) (string, object) {
	input := make([]object, 0, len(history))
	for _, m := range history {
		switch m.Role {
		case "user":
			if parts := interactionParts(m.Content); len(parts) > 0 {
				input = append(input, object{"type": "user_input", "content": parts})
			}
		case "assistant":
			input = c.assistantSteps(input, m)
		case "toolResult":
			item := object{
				"type":    "function_result",
				"call_id": m.ToolCallID,
				"name":    m.ToolName,
				"result":  toolText(m.Content),
			}
			if hasImages(m.Content) {
				item["result"] = interactionParts(m.Content)
			}
			if m.IsError {
				item["is_error"] = true
			}
			input = append(input, item)
		}
	}
	body := object{"model": c.Model, "input": input, "stream": true, "store": false}
	if c.System != "" {
		body["system_instruction"] = c.System
	}
	config := object{}
	if level := catalog.ClampLevel(meta.ThinkingLevels(), c.Thinking); level != "off" {
		if mapped := meta.ThinkingLevelMap[level]; mapped != nil {
			level = *mapped
		}
		config["thinking_level"] = level
		config["thinking_summaries"] = "auto"
	}
	if c.Interactions.MaxTokens > 0 {
		config["max_output_tokens"] = c.Interactions.MaxTokens
	}
	if len(tools) > 0 {
		functions := make([]object, 0, len(tools))
		for _, t := range tools {
			functions = append(
				functions,
				object{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Parameters},
			)
		}
		body["tools"] = functions
		if c.Interactions.ToolChoice != nil {
			config["tool_choice"] = c.Interactions.ToolChoice
		}
	}
	if len(config) > 0 {
		body["generation_config"] = config
	}
	return "/interactions:createPerUserQuota", body
}

func interactionParts(blocks []agent.Block) []object {
	var out []object
	for _, b := range blocks {
		switch b.Type {
		case "text":
			out = append(out, object{"type": "text", "text": b.Text})
		case "image":
			out = append(out, object{"type": "image", "mime_type": b.MIMEType, "data": b.Data})
		}
	}
	return out
}

func (c Client) assistantSteps(steps []object, m agent.Message) []object {
	same := m.Model == c.Model && m.Provider == c.Provider && m.API == interactionsAPI
	signed := false
	for _, b := range m.Content {
		switch b.Type {
		case "thinking":
			if !same || b.Redacted {
				continue
			}
			step := object{"type": "thought"}
			if b.ThinkingSignature != "" {
				signed = true
				step["signature"] = b.ThinkingSignature
			}
			if strings.TrimSpace(b.Thinking) != "" {
				step["summary"] = []object{{"type": "text", "text": b.Thinking}}
			}
			steps = append(steps, step)
		case "text":
			if b.Text == "" {
				continue
			}
			text := object{"type": "text", "text": b.Text}
			if i := len(steps) - 1; i >= 0 && steps[i]["type"] == "model_output" {
				steps[i]["content"] = append(steps[i]["content"].([]object), text)
			} else {
				steps = append(steps, object{"type": "model_output", "content": []object{text}})
			}
		case "toolCall":
			if !signed {
				// Google's placeholder for unsigned function calls imported from another model.
				steps = append(steps, object{"type": "thought", "signature": "skip_thought_signature_validator"})
				signed = true
			}
			steps = append(steps, object{"type": "function_call", "name": b.Name, "id": b.ID, "arguments": b.Arguments})
		}
	}
	return steps
}

type interactionEvent struct {
	Type  string `json:"event_type"`
	Index *int
	Step  struct{ Type, Signature, ID, Name string }
	Delta struct {
		Type, Text, Signature, Arguments string
		Content                          struct{ Type, Text string }
	}
	Interaction struct {
		Status, ID string
		Usage      *struct {
			Input    int `json:"total_input_tokens"`
			Output   int `json:"total_output_tokens"`
			Cached   int `json:"total_cached_tokens"`
			Thoughts int `json:"total_thought_tokens"`
			Total    int `json:"total_tokens"`
		}
	}
	Error struct{ Message string }
}

func (c Client) readInteractions(r io.Reader, delta func(string), m *agent.Message) ([]agent.Block, error) {
	s := c.indexedBlocks(m, delta)
	err := readEvents(r, func(data []byte) error {
		var e interactionEvent
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		switch e.Type {
		case "interaction.completed":
			if err := s.completeInteraction(e); err != nil {
				return err
			}
			return io.EOF
		case "step.start", "step.delta", "step.stop":
			if e.Index == nil || *e.Index < 0 {
				return errors.New("invalid Google step index")
			}
			return s.step(*e.Index, e)
		case "error":
			return fmt.Errorf("google interaction: %s", e.Error.Message)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.blocks, nil
}

func (s *indexedBlocks) step(index int, e interactionEvent) error {
	open := s.byIndex[index]
	if e.Type == "step.start" {
		if open != nil {
			return fmt.Errorf("duplicate Google step %d", index)
		}
		switch e.Step.Type {
		case "thought":
			s.begin(index, agent.Block{Type: "thinking"}).signature.WriteString(e.Step.Signature)
		case "model_output":
			s.begin(index, agent.Block{Type: "text"})
		case "function_call":
			s.begin(index, agent.Block{Type: "toolCall", ID: e.Step.ID, Name: e.Step.Name})
		}
		return nil
	}
	if open == nil {
		return nil
	} // Server-side search and code execution are not assistant blocks.
	if open.closed {
		return fmt.Errorf("update after Google step %d stopped", index)
	}
	if e.Type == "step.stop" {
		return s.closeBlock(open)
	}
	d := e.Delta
	var part string
	switch {
	case d.Type == "text" && open.kind == "text":
		part = d.Text
		s.delta(part)
	case d.Type == "thought_summary" && open.kind == "thinking" && d.Content.Type == "text":
		part = d.Content.Text
	case d.Type == "thought_signature" && open.kind == "thinking":
		open.signature.WriteString(d.Signature)
		return nil
	case d.Type == "arguments_delta" && open.kind == "toolCall":
		part = d.Arguments
	default:
		return nil
	}
	open.value.WriteString(part)
	s.updates.push(open.pos, strings.ToLower(open.kind), part, "", "")
	return nil
}

func (s *indexedBlocks) completeInteraction(e interactionEvent) error {
	raw := e.Interaction
	m := s.message
	m.ResponseID, m.RawStopReason = raw.ID, raw.Status
	if u := raw.Usage; u != nil {
		m.Usage = &agent.Usage{
			Input:       max(0, u.Input-u.Cached),
			Output:      u.Output + u.Thoughts,
			CacheRead:   u.Cached,
			Reasoning:   u.Thoughts,
			TotalTokens: u.Total,
		}
		s.updates.setUsage(m.Usage)
	}
	switch raw.Status {
	case "completed":
		m.StopReason = "stop"
	case "requires_action":
		m.StopReason = "toolUse"
	case "incomplete":
		m.StopReason = "length"
	default:
		m.StopReason = "error"
		return fmt.Errorf("interaction ended with status %q", raw.Status)
	}
	for _, b := range s.byIndex {
		if b.closed {
			continue
		}
		if b.kind == "toolCall" && m.StopReason != "length" {
			return io.ErrUnexpectedEOF
		}
		if err := s.closeBlock(b); err != nil {
			return err
		}
	}
	return nil
}
