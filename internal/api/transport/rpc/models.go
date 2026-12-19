package rpc

import (
	"errors"
	"slices"
)

type Model struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	API      string `json:"api"`
}

type ModelControl interface {
	Available() []Model
	Select(provider, id string) (Model, error)
	Levels() []string
	SetLevel(string)
	SetRetry(bool)
}

func (s *server) modelCommand(r request) (any, error) {
	control := s.state.Models
	if control == nil {
		return nil, errors.New("no model controller")
	}
	if r.Type == "get_available_models" {
		return object{"models": control.Available()}, nil
	}
	if r.Type == "get_available_thinking_levels" {
		return object{"levels": control.Levels()}, nil
	}
	if s.cancel != nil {
		return nil, errors.New("agent busy")
	}
	switch r.Type {
	case "set_auto_retry":
		control.SetRetry(r.Enabled)
		return nil, nil
	case "set_thinking_level", "cycle_thinking_level":
		levels := control.Levels()
		level := r.Level
		if r.Type == "cycle_thinking_level" {
			if len(levels) < 2 {
				return nil, nil
			}
			level = levels[(slices.Index(levels, s.state.Thinking)+1)%len(levels)]
		}
		if !slices.Contains(levels, level) {
			return nil, errors.New("unsupported thinking level")
		}
		control.SetLevel(level)
		s.state.Thinking = level
		if r.Type == "cycle_thinking_level" {
			return object{"level": level}, nil
		}
		return nil, nil
	case "cycle_model":
		models := control.Available()
		if len(models) < 2 {
			return nil, nil
		}
		i := slices.IndexFunc(models, func(m Model) bool { return m.ID == s.state.Model && m.Provider == s.state.Provider })
		next := models[(i+1)%len(models)]
		r.Provider, r.ModelID = next.Provider, next.ID
	}
	m, err := control.Select(r.Provider, r.ModelID)
	if err != nil {
		return nil, err
	}
	s.state.Provider, s.state.Model = m.Provider, m.ID
	if !slices.Contains(control.Levels(), s.state.Thinking) {
		s.state.Thinking = "off"
		control.SetLevel("off")
	}
	if r.Type == "cycle_model" {
		return object{"model": m, "thinkingLevel": s.state.Thinking, "isScoped": false}, nil
	}
	return m, nil
}
