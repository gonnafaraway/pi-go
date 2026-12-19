package llm

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aws/smithy-go/eventstream"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type bedrockEvent struct {
	ContentBlockIndex         *int
	Role, StopReason, Message string
	Start                     struct {
		ToolUse *struct{ ToolUseID, Name string }
	}
	Delta struct {
		Text             *string
		ToolUse          *struct{ Input string }
		ReasoningContent *struct {
			Text, Signature string
			RedactedContent []byte
		}
	}
	Usage *struct {
		InputTokens, OutputTokens, TotalTokens      int
		CacheReadInputTokens, CacheWriteInputTokens int
		CacheDetails                                []struct {
			TTL         string
			InputTokens int
		}
	}
}

type bedrockBlock struct {
	pos              int
	kind             string
	value, signature strings.Builder
	redacted         []byte
	closed           bool
}

type bedrockStream struct {
	message          *agent.Message
	blocks           []agent.Block
	byIndex          map[int]*bedrockBlock
	delta            func(string)
	updates          *updates
	started, stopped bool
}

func (c Client) readBedrock(r io.Reader, delta func(string), m *agent.Message) ([]agent.Block, error) {
	s := bedrockStream{message: m, delta: delta, updates: c.updates, byIndex: map[int]*bedrockBlock{}}
	decoder := eventstream.NewDecoder()
	var buf []byte
	for {
		frame, err := decoder.Decode(r, buf)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read Bedrock event: %w", err)
		}
		if err := s.frame(frame); err != nil {
			return nil, err
		}
		buf = frame.Payload[:0]
	}
	if !s.stopped {
		return nil, io.ErrUnexpectedEOF
	}
	return s.blocks, nil
}

func (s *bedrockStream) frame(f eventstream.Message) error {
	var e bedrockEvent
	if err := json.Unmarshal(f.Payload, &e); err != nil {
		return fmt.Errorf("decode Bedrock event: %w", err)
	}
	if ex := f.Headers.Get(":exception-type"); ex != nil {
		return fmt.Errorf("bedrock %s: %s", ex.String(), e.Message)
	}
	kind := f.Headers.Get(":event-type")
	if kind == nil {
		return errors.New("missing Bedrock event type")
	}
	if s.stopped && kind.String() != "metadata" {
		return errors.New("unexpected event after Bedrock stop")
	}
	switch kind.String() {
	case "messageStart":
		if s.started || e.Role != "assistant" {
			return errors.New("invalid Bedrock message start")
		}
		s.started = true
	case "contentBlockStart", "contentBlockDelta", "contentBlockStop":
		if !s.started || e.ContentBlockIndex == nil || *e.ContentBlockIndex < 0 {
			return errors.New("invalid Bedrock content index")
		}
		return s.content(kind.String(), *e.ContentBlockIndex, e)
	case "messageStop":
		if !s.started {
			return errors.New("missing Bedrock message start")
		}
		return s.stop(e.StopReason)
	case "metadata":
		if raw := e.Usage; raw != nil {
			u := &agent.Usage{
				Input:       raw.InputTokens,
				Output:      raw.OutputTokens,
				CacheRead:   raw.CacheReadInputTokens,
				CacheWrite:  raw.CacheWriteInputTokens,
				TotalTokens: raw.TotalTokens,
			}
			if u.TotalTokens == 0 {
				u.TotalTokens = u.Input + u.Output
			}
			for _, detail := range raw.CacheDetails {
				if detail.TTL == "1h" {
					u.CacheWrite1h += detail.InputTokens
				}
			}
			s.message.Usage = u
		}
	default:
		return fmt.Errorf("unsupported Bedrock event %q", kind.String())
	}
	return nil
}

func (s *bedrockStream) begin(index int, b agent.Block) *bedrockBlock {
	open := &bedrockBlock{kind: b.Type, pos: len(s.blocks)}
	s.byIndex[index] = open
	s.blocks = append(s.blocks, b)
	s.updates.push(open.pos, strings.ToLower(b.Type), "", b.ID, b.Name)
	return open
}

func (s *bedrockStream) content(kind string, index int, e bedrockEvent) error {
	open := s.byIndex[index]
	if open != nil && open.closed {
		return fmt.Errorf("attempt to update closed Bedrock block %d", index)
	}
	switch kind {
	case "contentBlockStart":
		tool := e.Start.ToolUse
		if open != nil || tool == nil || tool.Name == "" || tool.ToolUseID == "" {
			return fmt.Errorf("invalid Bedrock tool start at %d", index)
		}
		s.begin(index, agent.Block{Type: "toolCall", ID: tool.ToolUseID, Name: tool.Name})
		return nil
	case "contentBlockStop":
		if open == nil {
			return fmt.Errorf("unknown Bedrock block %d", index)
		}
		return s.closeBlock(open)
	}
	d := e.Delta
	switch {
	case d.Text != nil:
		if open == nil {
			open = s.begin(index, agent.Block{Type: "text"})
		}
		if open.kind != "text" {
			return errors.New("unexpected Bedrock text delta")
		}
		open.value.WriteString(*d.Text)
		s.updates.push(open.pos, "text", *d.Text, "", "")
		s.delta(*d.Text)
	case d.ToolUse != nil:
		if open == nil || open.kind != "toolCall" {
			return errors.New("unexpected Bedrock tool delta")
		}
		open.value.WriteString(d.ToolUse.Input)
		s.updates.push(open.pos, "toolcall", d.ToolUse.Input, "", "")
	case d.ReasoningContent != nil:
		if open == nil {
			open = s.begin(index, agent.Block{Type: "thinking"})
		}
		if open.kind != "thinking" {
			return errors.New("unexpected Bedrock reasoning delta")
		}
		part := d.ReasoningContent
		value := part.Text
		if len(part.RedactedContent) > 0 {
			if len(open.redacted) == 0 {
				value += "[Reasoning redacted]"
			}
			open.redacted = append(open.redacted, part.RedactedContent...)
		} else if len(open.redacted) == 0 {
			open.signature.WriteString(part.Signature)
		}
		open.value.WriteString(value)
		s.updates.push(open.pos, "thinking", value, "", "")
	default:
		return errors.New("missing Bedrock content delta")
	}
	return nil
}

func (s *bedrockStream) closeBlock(open *bedrockBlock) error {
	b := &s.blocks[open.pos]
	switch b.Type {
	case "text":
		b.Text = open.value.String()
	case "thinking":
		b.Thinking = open.value.String()
		b.ThinkingSignature = open.signature.String()
		if len(open.redacted) > 0 {
			b.Redacted = true
			b.ThinkingSignature = base64.StdEncoding.EncodeToString(open.redacted)
		}
	case "toolCall":
		args := open.value.String()
		if s.message.StopReason == "length" {
			args = "{}"
		}
		tool, err := call(b.ID, b.Name, args)
		if err != nil {
			return err
		}
		*b = tool
	}
	open.closed = true
	s.updates.end(open.pos, *b)
	return nil
}

func (s *bedrockStream) stop(reason string) error {
	s.message.RawStopReason = reason
	switch reason {
	case "end_turn", "stop_sequence":
		s.message.StopReason = "stop"
	case "max_tokens", "model_context_window_exceeded":
		s.message.StopReason = "length"
	case "tool_use":
		s.message.StopReason = "toolUse"
	default:
		s.message.StopReason = "error"
		return fmt.Errorf("bedrock stopped with %q", reason)
	}
	for _, open := range s.byIndex {
		if open.closed {
			continue
		}
		if open.kind == "toolCall" && s.message.StopReason != "length" {
			return io.ErrUnexpectedEOF
		}
		if err := s.closeBlock(open); err != nil {
			return err
		}
	}
	s.stopped = true
	return nil
}
