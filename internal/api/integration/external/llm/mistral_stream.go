package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type mistralChunk struct {
	ID      string
	Usage   *mistralUsage
	Choices []struct {
		Reason string `json:"finish_reason"`
		Delta  struct {
			Content json.RawMessage
			Calls   []mistralCall `json:"tool_calls"`
		}
	}
}

type mistralCall struct {
	Index    *int
	ID       string
	Function struct {
		Name      string
		Arguments json.RawMessage
	}
}

type mistralUsage struct {
	Prompt      int `json:"prompt_tokens"`
	Completion  int `json:"completion_tokens"`
	Total       int `json:"total_tokens"`
	PluralCamel struct {
		Cached *int `json:"cachedTokens"`
	} `json:"promptTokensDetails"`
	Plural struct {
		Cached *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	SingleCamel struct {
		Cached *int `json:"cachedTokens"`
	} `json:"promptTokenDetails"`
	Single struct {
		Cached *int `json:"cached_tokens"`
	} `json:"prompt_token_details"`
	NumCached *int `json:"numCachedTokens"`
	Cached    *int `json:"num_cached_tokens"`
}

func (raw mistralUsage) normalized() *agent.Usage {
	u := agent.Usage{Input: max(0, raw.Prompt), Output: max(0, raw.Completion), TotalTokens: raw.Total}
	for _, v := range []*int{raw.PluralCamel.Cached, raw.Plural.Cached, raw.SingleCamel.Cached, raw.Single.Cached, raw.NumCached, raw.Cached} {
		if v != nil {
			u.CacheRead = min(u.Input, max(0, *v))
			u.Input -= u.CacheRead
			break
		}
	}
	if u.TotalTokens <= 0 {
		u.TotalTokens = u.Input + u.Output + u.CacheRead
	}
	return &u
}

type mistralStream struct {
	toolStream
	updates *updates
	delta   func(string)
	current int
	text    strings.Builder
}

func (s *mistralStream) endText() {
	if s.current < 0 {
		return
	}
	b := &s.blocks[s.current]
	if b.Type == "thinking" {
		b.Thinking = s.text.String()
	} else {
		b.Text = s.text.String()
	}
	s.updates.end(s.current, *b)
	s.current = -1
	s.text.Reset()
}

func (s *mistralStream) appendText(kind, part string) {
	if part == "" {
		return
	}
	if s.current < 0 || s.blocks[s.current].Type != kind {
		s.endText()
		s.current = len(s.blocks)
		s.blocks = append(s.blocks, agent.Block{Type: kind})
	}
	s.text.WriteString(part)
	s.updates.push(s.current, kind, part, "", "")
	if kind == "text" {
		s.delta(part)
	}
}

func (s *mistralStream) content(raw json.RawMessage) error {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		s.appendText("text", text)
		return nil
	}
	if raw[0] == '[' {
		var parts []json.RawMessage
		if err := json.Unmarshal(raw, &parts); err != nil {
			return err
		}
		for _, part := range parts {
			if len(part) > 0 && part[0] == '[' {
				return errors.New("nested Mistral content array")
			}
			if err := s.content(part); err != nil {
				return err
			}
		}
		return nil
	}
	var item struct {
		Type, Text string
		Thinking   []struct{ Type, Text string }
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return err
	}
	switch item.Type {
	case "text":
		s.appendText("text", item.Text)
	case "thinking":
		for _, thought := range item.Thinking {
			if thought.Type == "text" {
				s.appendText("thinking", thought.Text)
			}
		}
	}
	return nil
}

func (s *mistralStream) tool(tc mistralCall) error {
	s.endText()
	f := fragment{ID: tc.ID, Index: tc.Index}
	if f.ID == "" || f.ID == "null" {
		index := 0
		if f.Index != nil {
			index = *f.Index
		}
		if _, ok := s.indices[index]; f.Index != nil && ok {
			f.ID = ""
		} else {
			f.ID = mistralIDs{}.normalize("toolcall:" + strconv.Itoa(index))
		}
	}
	f.Function.Name = tc.Function.Name
	args := tc.Function.Arguments
	if len(args) != 0 && args[0] == '"' {
		if err := json.Unmarshal(args, &f.Function.Arguments); err != nil {
			return err
		}
	} else if len(args) > 0 && args[0] == '{' {
		f.Function.Arguments = string(args)
	} else if len(args) > 0 && string(args) != "null" {
		return errors.New("invalid Mistral tool arguments")
	}
	return s.addCall(f, s.updates)
}

func (s *mistralStream) accept(chunk mistralChunk, m *agent.Message) error {
	if chunk.Choices == nil {
		return errors.New("invalid Mistral streaming event")
	}
	if m.ResponseID == "" {
		m.ResponseID = chunk.ID
	}
	if chunk.Usage != nil {
		m.Usage = chunk.Usage.normalized()
		s.updates.setUsage(m.Usage)
	}
	if len(chunk.Choices) == 0 {
		return nil
	}
	choice := chunk.Choices[0]
	if choice.Reason != "" {
		m.RawStopReason = choice.Reason
		switch choice.Reason {
		case "stop":
			m.StopReason = "stop"
		case "length", "model_length":
			m.StopReason = "length"
		case "tool_calls":
			m.StopReason = "toolUse"
		default:
			m.StopReason = "error"
			return fmt.Errorf("provider stopped with: %s", choice.Reason)
		}
	}
	if err := s.content(choice.Delta.Content); err != nil {
		return err
	}
	for _, tc := range choice.Delta.Calls {
		if err := s.tool(tc); err != nil {
			return err
		}
	}
	return nil
}

func (c Client) readMistral(r io.Reader, delta func(string), m *agent.Message) ([]agent.Block, error) {
	s := mistralStream{toolStream: newToolStream(), current: -1, delta: delta, updates: c.updates}
	err := scanEvents(r, func(data []byte) error {
		if bytes.Equal(data, []byte("[DONE]")) {
			return io.EOF
		}
		var chunk mistralChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			return err
		}
		return s.accept(chunk, m)
	})
	if err != nil {
		return nil, err
	}
	if m.RawStopReason == "" {
		return nil, errors.New("missing finish reason in Mistral stream")
	}

	s.endText()
	return s.finishCalls(m.StopReason)
}
