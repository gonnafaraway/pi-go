package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type fragment struct {
	Index    *int
	ID       string
	Function struct{ Name, Arguments string }
}

type completionEvent struct {
	ID      string
	Model   string
	Usage   *completionUsage
	Error   *struct{ Message string }
	Choices []struct {
		Delta struct {
			reasoningDelta
			Content string
			Calls   []fragment `json:"tool_calls"`
		}
		Reason string `json:"finish_reason"`
	}
}

type completionUsage struct {
	Prompt        int  `json:"prompt_tokens"`
	Completion    int  `json:"completion_tokens"`
	Hits          *int `json:"prompt_cache_hit_tokens"`
	Cached        int  `json:"cached_tokens"`
	Reasoning     int  `json:"reasoning_tokens"`
	PromptDetails struct {
		Cached  *int `json:"cached_tokens"`
		Written int  `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u completionUsage) normalized() *agent.Usage {
	read := u.Cached
	if u.PromptDetails.Cached != nil {
		read = *u.PromptDetails.Cached
	} else if u.Hits != nil {
		read = *u.Hits
	}
	read = max(0, read)
	write := max(0, u.PromptDetails.Written)
	reasoning := u.CompletionDetails.Reasoning
	if reasoning == 0 {
		reasoning = u.Reasoning
	}
	input := max(0, u.Prompt-read-write)
	output := max(0, u.Completion)
	return &agent.Usage{
		Input: input, Output: output,
		CacheRead: read, CacheWrite: write, Reasoning: max(0, reasoning),
		TotalTokens: input + output + read + write,
	}
}

func (c Client) applyRouterCost(data []byte, usage *agent.Usage, meta catalog.Model) {
	if c.Provider != "openrouter" {
		endpoint, err := url.Parse(c.BaseURL)
		if err != nil {
			return
		}
		host := strings.ToLower(endpoint.Hostname())
		if host != "openrouter.ai" && !strings.HasSuffix(host, ".openrouter.ai") {
			return
		}
	}
	// A malformed optional accounting field must not discard a valid reply.
	var event struct{ Usage routerUsage }
	if json.Unmarshal(data, &event) != nil {
		return
	}
	if total, ok := event.Usage.billed(false); ok {
		cost := meta.Estimate(*usage)
		cost.Total = total
		cost.TotalFromProvider = true
		usage.Cost = &cost
	}
}

type completionState struct {
	thinking    completionThinking
	text        strings.Builder
	hasThinking bool
	blocks      []agent.Block
	indices     map[int]int
	ids         map[string]int
	arguments   textStreams
}

func (s *completionState) accept(e completionEvent, m *agent.Message, delta func(string), u *updates) error {
	if e.Error != nil {
		return fmt.Errorf("provider: %s", e.Error.Message)
	}
	if m.ResponseID == "" {
		m.ResponseID = e.ID
	}
	if e.Model != "" {
		m.ResponseModel = e.Model
	}
	if len(e.Choices) == 0 {
		return nil
	}
	choice := e.Choices[0]
	switch choice.Reason {
	case "":
	case "stop", "end":
		m.StopReason = "stop"
	case "tool_calls", "function_call":
		m.StopReason = "toolUse"
	case "length":
		m.StopReason = "length"
	default:
		return fmt.Errorf("incomplete response: %s", choice.Reason)
	}
	d := choice.Delta
	if s.thinking.accept(m.Provider, d.reasoningDelta, u) && !s.hasThinking {
		s.blocks = append(s.blocks, agent.Block{Type: "thinking"})
		s.hasThinking = true
	}
	if d.Content != "" {
		if s.text.Len() == 0 {
			s.blocks = append(s.blocks, agent.Block{Type: "text"})
		}
		s.text.WriteString(d.Content)
		u.push(0, "text", d.Content, "", "")
		delta(d.Content)
	}
	for _, part := range d.Calls {
		if err := s.addCall(part, u); err != nil {
			return err
		}
	}
	return nil
}

// Some gateways emit a call ID before its index. Keep block order independent
// of provider indices and reject conflicting identities before tool execution.
func (s *completionState) addCall(part fragment, u *updates) error {
	pos, known := s.ids[part.ID]
	if part.Index != nil {
		if *part.Index < 0 {
			return fmt.Errorf("negative tool index %d", *part.Index)
		}
		if index, ok := s.indices[*part.Index]; ok {
			if known && index != pos {
				return fmt.Errorf("conflicting tool index %d", *part.Index)
			}
			pos, known = index, true
		}
	}
	if !known {
		pos = len(s.blocks)
		s.blocks = append(s.blocks, agent.Block{Type: "toolCall"})
	}
	block := &s.blocks[pos]
	if part.Index != nil {
		s.indices[*part.Index] = pos
	}
	if part.ID != "" {
		if block.ID != "" && block.ID != part.ID {
			return fmt.Errorf("changed tool ID at block %d", pos)
		}
		block.ID = part.ID
		s.ids[part.ID] = pos
	}
	if block.Name == "" {
		block.Name = part.Function.Name
	}
	s.arguments.write(pos, part.Function.Arguments)
	u.push(pos, "toolcall", part.Function.Arguments, block.ID, block.Name)
	return nil
}

func (s *completionState) finish(reason string) ([]agent.Block, error) {
	for i, b := range s.blocks {
		switch b.Type {
		case "thinking":
			s.blocks[i] = s.thinking.block()
		case "text":
			s.blocks[i].Text = s.text.String()
		case "toolCall":
			args := s.arguments.value(i)
			if reason == "length" {
				args = "{}"
			}
			block, err := call(b.ID, b.Name, args)
			if err != nil {
				return nil, err
			}
			s.blocks[i] = block
		}
	}
	return s.blocks, nil
}

func (c Client) readCompletion(
	r io.Reader,
	delta func(string),
	m *agent.Message,
	meta catalog.Model,
) ([]agent.Block, error) {
	state := completionState{indices: map[int]int{}, ids: map[string]int{}, arguments: make(textStreams)}
	err := stream(r, func(data []byte) error {
		var event completionEvent
		if err := json.Unmarshal(data, &event); err != nil {
			return err
		}
		if event.Usage != nil {
			m.Usage = event.Usage.normalized()
			c.applyRouterCost(data, m.Usage, meta)
		}
		return state.accept(event, m, delta, c.updates)
	})
	if err != nil {
		return nil, err
	}
	return state.finish(m.StopReason)
}
