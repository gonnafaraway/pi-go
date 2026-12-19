package llm

import (
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type toolStream struct {
	blocks    []agent.Block
	indices   map[int]int
	ids       map[string]int
	arguments textStreams
}

func newToolStream() toolStream {
	return toolStream{indices: map[int]int{}, ids: map[string]int{}, arguments: make(textStreams)}
}

// Some gateways emit a call ID before its index. Keep block order independent
// of provider indices and reject conflicting identities before tool execution.
func (s *toolStream) addCall(part fragment, u *updates) error {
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

func (s *toolStream) finishCalls(reason string) ([]agent.Block, error) {
	for i, b := range s.blocks {
		if b.Type != "toolCall" {
			continue
		}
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
	return s.blocks, nil
}
