package rpc

import (
	"context"
	"errors"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (s *server) sessionCommand(ctx context.Context, r request) (any, error) {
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
	var reason string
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
		reason = "new"
		if s.chat.BeforeSwitch(ctx, reason, "") {
			return object{"cancelled": true}, nil
		}
		next, err = log.New(r.ParentSession)
	case "switch_session":
		reason = "resume"
		if s.chat.BeforeSwitch(ctx, reason, r.SessionPath) {
			return object{"cancelled": true}, nil
		}
		next, err = session.Load(r.SessionPath)
	case "clone", "fork":
		reason = "fork"
		if s.chat.BeforeFork(ctx, r.EntryID, r.Type == "clone", log.Leaf()) {
			return object{"cancelled": true}, nil
		}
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
	history := next.History()
	next.SetVirtualLookup(chat.VirtualLookup(s.state.Models))
	saved := next.Selection()
	fresh := r.Type == "new_session" || r.Type == "switch_session" && len(history) == 0
	if fresh {
		saved = catalog.Selection{}
	}
	choice := chat.RestoreSelection(
		s.state.Models,
		saved,
		catalog.Selection{Provider: s.state.Provider, ID: s.state.Model, Thinking: s.state.Thinking},
		false,
		false,
	)
	if fresh && choice.Provider != "" && choice.ID != "" {
		if err := next.InitializeModel(choice.Provider, choice.ID, choice.Thinking); err != nil {
			return nil, err
		}
	}
	s.state.Provider, s.state.Model, s.state.Thinking = choice.Provider, choice.ID, choice.Thinking
	removed := s.queue.Clear()
	if len(removed.Steering)+len(removed.FollowUp) > 0 {
		s.publishQueue()
	}
	s.chat.ShutdownSession(ctx, reason, next.Path)
	s.state.Log = next
	s.state.ID = next.ID
	s.state.Path = next.Path
	s.history = append([]agent.Message{}, history...)
	s.chat.Switch(next, history)
	s.chat.StartSession(ctx, reason, log.Path)
	return response, nil
}
