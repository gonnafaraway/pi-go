package rpc

import (
	"errors"
	"net/url"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

// A model advertises per-token rates. The total charge belongs to usage only.
type modelInfo struct {
	catalog.Model
	Cost modelRates `json:"cost"`
}

type modelRates struct {
	Input       float64        `json:"input"`
	Output      float64        `json:"output"`
	CacheRead   float64        `json:"cacheRead"`
	CacheWrite  float64        `json:"cacheWrite"`
	Tiers       []catalog.Tier `json:"tiers,omitempty"`
	ImageOutput *float64       `json:"imageOutput,omitempty"`
}

func describeModel(model catalog.Model) modelInfo {
	model.Headers = nil
	if model.Type == "chat" {
		model.Type = ""
	}
	if model.BaseURL != "" {
		endpoint, err := url.Parse(model.BaseURL)
		if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" ||
			endpoint.Fragment != "" || endpoint.Scheme != "https" && endpoint.Scheme != "http" {
			model.BaseURL = ""
		}
	}
	p := model.Cost
	return modelInfo{Model: model, Cost: modelRates{
		Input:       p.Input,
		Output:      p.Output,
		CacheRead:   p.CacheRead,
		CacheWrite:  p.CacheWrite,
		Tiers:       p.Tiers,
		ImageOutput: p.ImageOutput,
	}}
}

func (s *server) modelCommand(r request) (any, error) {
	control := s.state.Models
	if control == nil {
		return nil, errors.New("no model controller")
	}
	if r.Type == "get_available_models" {
		available := control.Available()
		models := make([]modelInfo, len(available))
		for i := range available {
			models[i] = describeModel(available[i])
		}
		return object{"models": models}, nil
	}
	if r.Type == "get_available_thinking_levels" {
		return object{"levels": control.Levels()}, nil
	}
	if s.cancel != nil {
		return nil, errors.New("agent busy")
	}
	var scoped bool
	var next catalog.Selection
	switch r.Type {
	case "set_auto_retry":
		control.SetRetry(r.Enabled)
		return nil, nil
	case "set_thinking_level", "cycle_thinking_level":
		levels := control.Levels()
		level := r.Level
		if r.Type == "cycle_thinking_level" {
			if len(levels) < 2 {
				return object(nil), nil
			}
			level = levels[(slices.Index(levels, s.state.Thinking)+1)%len(levels)]
		}
		if !slices.Contains(levels, level) {
			switch level {
			case "off", "minimal", "low", "medium", "high", "xhigh", "max":
				level = catalog.ClampLevel(levels, level)
			default:
				return nil, errors.New("unsupported thinking level")
			}
		}
		if r.Type == "set_thinking_level" && s.state.Thinking == level {
			return nil, nil
		}
		if s.state.Log != nil {
			if err := s.state.Log.SaveThinking(level); err != nil {
				return nil, err
			}
		}
		control.SetLevel(level)
		s.state.Thinking = level
		if r.Type == "cycle_thinking_level" {
			return object{"level": level}, nil
		}
		return nil, nil
	case "cycle_model":
		next, scoped = chat.CycleTarget(control, s.state.Provider, s.state.Model, 1)
		if next.ID == "" {
			return object(nil), nil
		}
		r.Provider, r.ModelID = next.Provider, next.ID
	}
	m, err := control.Select(r.Provider, r.ModelID)
	if err != nil {
		return nil, err
	}
	s.state.Provider, s.state.Model = m.Provider, m.ID
	if next.Thinking != "" {
		s.state.Thinking = next.Thinking
	}
	s.state.Thinking = catalog.ClampLevel(control.Levels(), s.state.Thinking)
	control.SetLevel(s.state.Thinking)
	if s.state.Log != nil {
		if err := s.state.Log.SaveModel(m.Provider, m.ID, s.state.Thinking); err != nil {
			return nil, err
		}
	}
	if r.Type == "cycle_model" {
		return object{"model": describeModel(m), "thinkingLevel": s.state.Thinking, "isScoped": scoped}, nil
	}
	return describeModel(m), nil
}
