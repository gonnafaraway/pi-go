package rpc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

// sessionError preserves the exact, case-sensitive error text of the Pi RPC protocol.
type sessionError string

func (e sessionError) Error() string { return string(e) }

func (s *server) sessionCommand(ctx context.Context, r request) (any, error) {
	log := s.state.Log
	if log == nil {
		return nil, fmt.Errorf("unsupported command %q", r.Type)
	}
	// Use only the prefix published by the writer while a turn is active.
	view := s.journal
	if s.cancel == nil {
		view = log.View()
	}
	switch r.Type {
	case "get_entries":
		entries, err := view.Entries(r.Since)
		if err != nil {
			return nil, sessionError("Entry not found: " + *r.Since)
		}
		return object{"entries": entries, "leafId": view.Leaf}, nil
	case "get_tree":
		return object{"tree": view.Tree(), "leafId": view.Leaf}, nil
	case "get_fork_messages":
		entries, _ := view.Entries(nil)
		messages := []object{}
		for _, e := range entries {
			if e.Message != nil && e.Message.Role == "user" {
				messages = append(messages, object{"entryId": e.ID, "text": session.Text(*e.Message)})
			}
		}
		return object{"messages": messages}, nil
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
		if strings.TrimSpace(r.Name) == "" {
			return nil, sessionError("Session name cannot be empty")
		}
		return nil, log.Rename(r.Name)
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
		next, err = session.LoadContext(ctx, r.SessionPath)
	case "clone", "fork":
		if r.Type == "clone" && log.Leaf() == nil {
			return nil, sessionError("Cannot clone session: no current entry selected")
		}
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
