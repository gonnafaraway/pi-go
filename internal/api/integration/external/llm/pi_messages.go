package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const piMessagesAPI = "pi-messages"

type PiMessagesOptions struct {
	Temperature    *float64 `json:"temperature,omitempty"`
	MaxTokens      int      `json:"maxTokens,omitempty"`
	Reasoning      string   `json:"reasoning,omitempty"`
	CacheRetention string   `json:"cacheRetention,omitempty"`
	SessionID      string   `json:"sessionId,omitempty"`
	ToolChoice     any      `json:"toolChoice,omitempty"`
	Debug          bool     `json:"-"`
}

func (c Client) piMessages(history []agent.Message, tools []agent.Tool) (string, object) {
	messages := make([]any, 0, len(history)+1)
	if c.System != "" || len(tools) > 0 {
		system := object{"role": "system", "content": c.System, "timestamp": time.Now().UnixMilli()}
		if len(tools) > 0 {
			system["toolsAdded"] = tools
		}
		messages = append(messages, system)
	}
	for _, m := range history {
		if m.Role == "user" && len(m.Content) == 1 && m.Content[0].Type == "text" {
			messages = append(messages, object{"role": "user", "content": m.Content[0].Text, "timestamp": m.Timestamp})
			continue
		}
		if m.Role == "toolResult" {
			messages = append(
				messages,
				object{
					"role":       m.Role,
					"toolCallId": m.ToolCallID,
					"toolName":   m.ToolName,
					"content":    m.Content,
					"isError":    m.IsError,
					"timestamp":  m.Timestamp,
				},
			)
			continue
		}
		messages = append(messages, m)
	}
	options := c.PiOptions
	if options.SessionID == "" {
		options.SessionID = c.SessionID
	}
	if options.Reasoning == "" {
		options.Reasoning = c.Thinking
	}
	path := "/messages"
	if options.Debug {
		path += "?debug=1"
	}
	return path, object{"model": c.Model, "context": object{"messages": messages}, "options": options}
}

type piEvent struct {
	Type, Reason, Delta, ID, ToolName                              string
	ContentIndex                                                   *int
	Content                                                        *string
	ContentSignature                                               string
	Redacted                                                       bool
	ToolCall                                                       *agent.Block
	Usage                                                          json.RawMessage
	ResponseID, ResponseModel, ProviderThinkingLevel, ErrorMessage string
}

type piStream struct {
	blocks  []agent.Block
	closed  []bool
	updates *updates
	delta   func(string)
}

func (s *piStream) accept(event piEvent) error {
	kind, phase, ok := strings.Cut(event.Type, "_")
	if !ok || event.ContentIndex == nil {
		return fmt.Errorf("invalid pi-messages event %q", event.Type)
	}
	index := *event.ContentIndex
	blockType := kind
	switch kind {
	case "text", "thinking":
	case "toolcall":
		blockType = "toolCall"
	default:
		return fmt.Errorf("unknown event %q", event.Type)
	}
	if phase == "start" {
		if index != len(s.blocks) {
			return fmt.Errorf("invalid contentIndex %d in %s", index, event.Type)
		}
		b := agent.Block{Type: blockType}
		if kind == "toolcall" {
			b.Name = event.ToolName
			b.ID = event.ID
		}
		s.blocks = append(s.blocks, b)
		s.closed = append(s.closed, false)
		s.updates.push(index, kind, "", b.ID, b.Name)
		return nil
	}
	if index < 0 || index >= len(s.blocks) || s.closed[index] || s.blocks[index].Type != blockType {
		return fmt.Errorf("invalid contentIndex %d in %s", index, event.Type)
	}
	if phase == "delta" {
		s.updates.push(index, kind, event.Delta, "", "")
		if kind == "text" {
			s.delta(event.Delta)
		}
		return nil
	}
	if phase != "end" {
		return fmt.Errorf("unknown event %q", event.Type)
	}
	b := &s.blocks[index]
	if kind == "toolcall" {
		call := event.ToolCall
		if call == nil || call.Type != "toolCall" || call.ID == "" || call.ID != b.ID || call.Name == "" ||
			call.Name != b.Name ||
			!json.Valid(call.Arguments) {
			return errors.New("invalid or conflicting pi-messages tool call")
		}
		*b = *call
	} else if event.Content == nil {
		return fmt.Errorf("missing content in %s", event.Type)
	} else if kind == "text" {
		b.Text = *event.Content
		b.TextSignature = event.ContentSignature
	} else {
		b.Thinking = *event.Content
		b.ThinkingSignature = event.ContentSignature
		b.Redacted = event.Redacted
	}
	s.closed[index] = true
	s.updates.end(index, *b)
	return nil
}

func (c Client) readPiMessages(
	r io.Reader,
	delta func(string),
	m *agent.Message,
	meta catalog.Model,
) ([]agent.Block, error) {
	state := piStream{updates: c.updates, delta: delta}
	m.API = piMessagesAPI
	m.Role = "assistant"
	m.Timestamp = time.Now().UnixMilli()
	if c.updates != nil {
		c.updates.partial.API = piMessagesAPI
		c.updates.partial.StopReason = "pending"
	}
	err := readEvents(r, func(data []byte) error {
		var event *piEvent
		if err := json.Unmarshal(data, &event); err != nil {
			return err
		}
		if event == nil || event.Type == "start" {
			return nil
		}
		if event.Type != "done" && event.Type != "error" {
			return state.accept(*event)
		}
		m.StopReason = event.Reason
		m.Usage = piUsage(event.Usage, meta)
		m.ResponseID = event.ResponseID
		m.ResponseModel = event.ResponseModel
		m.ProviderThinkingLevel = event.ProviderThinkingLevel
		if event.Type == "error" {
			if event.Reason == "aborted" {
				return context.Canceled
			}
			if event.ErrorMessage != "" {
				return errors.New(event.ErrorMessage)
			}
			return errors.New("pi-messages stream failed")
		}
		if event.Reason != "stop" && event.Reason != "length" && event.Reason != "toolUse" {
			return fmt.Errorf("unexpected stop reason %q", event.Reason)
		}
		for _, closed := range state.closed {
			if !closed {
				return io.ErrUnexpectedEOF
			}
		}
		return io.EOF
	})
	if err != nil {
		return nil, err
	}
	return state.blocks, nil
}
