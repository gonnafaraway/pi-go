package rpc

import (
	"errors"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (s *server) sessionCommand(r request) (any, error) {
	log := s.state.Log
	if log == nil {
		return nil, fmt.Errorf("unsupported command %q", r.Type)
	}
	if s.cancel != nil {
		return nil, errors.New("session operation requires idle agent")
	}
	var next *session.Log
	var err error
	response := object{"cancelled": false}
	switch r.Type {
	case "set_session_name":
		return nil, log.Rename(r.Name)
	case "get_entries":
		entries, err := log.Entries(r.Since)
		if err != nil {
			return nil, err
		}
		return object{"entries": entries, "leafId": log.Leaf()}, nil
	case "get_tree":
		return object{"tree": log.Tree(), "leafId": log.Leaf()}, nil
	case "get_fork_messages":
		entries, _ := log.Entries("")
		messages := []object{}
		for _, e := range entries {
			if e.Message != nil && e.Message.Role == "user" {
				messages = append(messages, object{"entryId": e.ID, "text": session.Text(*e.Message)})
			}
		}
		return object{"messages": messages}, nil
	case "export_html":
		path, err := log.Export(r.OutputPath)
		if err != nil {
			return nil, err
		}
		return object{"path": path}, nil
	case "new_session":
		next, err = log.New(r.ParentSession)
	case "switch_session":
		next, err = session.Load(r.SessionPath)
	case "clone", "fork":
		var text string
		next, text, err = log.Fork(r.EntryID, r.Type == "clone")
		if r.Type == "fork" {
			response["text"] = text
		}
	default:
		return nil, fmt.Errorf("unsupported command %q", r.Type)
	}
	if err != nil {
		return nil, err
	}
	choice := chat.RestoreSelection(
		s.state.Models,
		next.Selection(),
		catalog.Selection{Provider: s.state.Provider, ID: s.state.Model, Thinking: s.state.Thinking},
		false,
		false,
	)
	if r.Type == "new_session" && choice.Provider != "" && choice.ID != "" {
		if err := next.SaveModel(choice.Provider, choice.ID, choice.Thinking); err != nil {
			return nil, err
		}
	}
	s.state.Provider, s.state.Model, s.state.Thinking = choice.Provider, choice.ID, choice.Thinking
	removed := s.queue.Clear()
	if len(removed.Steering)+len(removed.FollowUp) > 0 {
		s.publishQueue()
	}
	s.state.Log = next
	s.state.ID = next.ID
	s.state.Path = next.Path
	s.history = append([]agent.Message{}, next.History()...)
	s.chat.Switch(next, next.History())
	return response, nil
}
