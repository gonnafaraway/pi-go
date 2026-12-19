package llm

import (
	"encoding/base64"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// indexedBlocks maps sparse wire indices to stable positions in the assistant reply.
type indexedBlocks struct {
	message *agent.Message
	blocks  []agent.Block
	byIndex map[int]*wireBlock
	delta   func(string)
	updates *updates
}

func (c Client) indexedBlocks(m *agent.Message, delta func(string)) indexedBlocks {
	return indexedBlocks{message: m, delta: delta, updates: c.updates, byIndex: map[int]*wireBlock{}}
}

type wireBlock struct {
	pos              int
	kind             string
	value, signature strings.Builder
	redacted         []byte
	closed           bool
}

func (s *indexedBlocks) begin(index int, b agent.Block) *wireBlock {
	open := &wireBlock{kind: b.Type, pos: len(s.blocks)}
	s.byIndex[index] = open
	s.blocks = append(s.blocks, b)
	s.updates.push(open.pos, strings.ToLower(b.Type), "", b.ID, b.Name)
	return open
}

func (s *indexedBlocks) closeBlock(open *wireBlock) error {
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
