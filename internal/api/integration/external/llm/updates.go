package llm

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type streamKey struct {
	kind  string
	index int
}

// textStreams keeps independent append-only buffers for interleaved output.
// Builder.String lets a previously published snapshot keep its original prefix.
type textStreams map[int]*strings.Builder

func (s textStreams) write(index int, part string) string {
	b := s[index]
	if b == nil {
		b = new(strings.Builder)
		s[index] = b
	}
	b.WriteString(part)
	return b.String()
}

func (s textStreams) value(index int) string {
	if b := s[index]; b != nil {
		return b.String()
	}
	return ""
}

type updates struct {
	text      textStreams
	emit      func(agent.Update)
	partial   agent.Message
	indices   map[streamKey]int
	closed    map[int]bool
	fragments map[int][]byte
}

// Stream reports typed content events. The returned message is authoritative.
func (c Client) Stream(
	ctx context.Context,
	h []agent.Message,
	tools []agent.Tool,
	emit func(agent.Update),
) (agent.Message, error) {
	if emit == nil {
		return c.Complete(ctx, h, tools, nil)
	}
	c.updates = c.newUpdates(emit)
	m, err := c.Complete(ctx, h, tools, nil)
	if err != nil && ctx.Err() != nil {
		// Keep the latest text snapshot for the journal without finalizing any tool.
		partial := c.updates.partial
		partial.Usage = m.Usage
		m = partial
	}
	return m, err
}

func (c Client) newUpdates(emit func(agent.Update)) *updates {
	return &updates{
		emit:    emit,
		indices: map[streamKey]int{},
		closed:  map[int]bool{},
		partial: agent.Message{
			Role:      "assistant",
			Provider:  c.Provider,
			Model:     c.Model,
			API:       c.API,
			Timestamp: time.Now().UnixMilli(),
		},
	}
}

func (u *updates) send(i int, kind, suffix, text string) {
	partial := u.partial
	partial.Content = slices.Clone(partial.Content)
	event := agent.Update{Type: kind + "_" + suffix, ContentIndex: i, Partial: &partial}
	switch suffix {
	case "delta":
		event.Delta = text
	case "end":
		b := partial.Content[i]
		if kind == "toolcall" {
			event.ToolCall = &b
		} else {
			event.Content = b.Text + b.Thinking
		}
	}
	u.emit(event)
}

func (u *updates) push(index int, kind, text, id, name string) {
	if u == nil {
		return
	}
	key := streamKey{kind, index}
	pos, ok := u.indices[key]
	if !ok {
		pos = len(u.partial.Content)
		u.indices[key] = pos
		block := agent.Block{Type: kind}
		if kind == "toolcall" {
			block.Type = "toolCall"
			block.ID = id
			block.Name = name
			block.Arguments = json.RawMessage("{}")
		}
		u.partial.Content = append(u.partial.Content, block)
		u.send(pos, kind, "start", "")
	}
	b := &u.partial.Content[pos]
	if id != "" {
		b.ID = id
	}
	if name != "" {
		b.Name = name
	}
	if text == "" {
		return
	}
	switch kind {
	case "text", "thinking":
		if u.text == nil {
			u.text = make(textStreams)
		}
		value := u.text.write(pos, text)
		if kind == "text" {
			b.Text = value
		} else {
			b.Thinking = value
		}
	case "toolcall":
		if u.fragments == nil {
			u.fragments = map[int][]byte{}
		}
		u.fragments[pos] = append(u.fragments[pos], text...)
		raw := u.fragments[pos]
		if strings.HasSuffix(strings.TrimSpace(text), "}") && json.Valid(raw) {
			b.Arguments = slices.Clone(raw)
		}
	}
	u.send(pos, kind, "delta", text)
}

func (u *updates) end(i int, b agent.Block) {
	if u == nil || u.closed[i] {
		return
	}
	u.partial.Content[i] = b
	u.closed[i] = true
	u.send(i, strings.ToLower(b.Type), "end", "")
}

// setUsage snapshots mutable counters so earlier deltas retain their totals.
func (u *updates) setUsage(usage *agent.Usage) {
	if u == nil || usage == nil {
		return
	}
	snapshot := *usage
	if usage.Cost != nil {
		cost := *usage.Cost
		snapshot.Cost = &cost
	}
	u.partial.Usage = &snapshot
}

func (u *updates) finish(m agent.Message) {
	u.setUsage(m.Usage)
	used := map[int]bool{}
	for _, b := range m.Content {
		kind := strings.ToLower(b.Type)
		index := -1
		for i, partial := range u.partial.Content {
			if !used[i] && partial.Type == b.Type && (b.Type != "toolCall" || b.ID == partial.ID || partial.ID == "") {
				index = i
				break
			}
		}
		if index < 0 {
			index = len(u.partial.Content)
			u.push(-1-index, kind, b.Text+b.Thinking+string(b.Arguments), b.ID, b.Name)
		}
		used[index] = true
		u.end(index, b)
	}
}
