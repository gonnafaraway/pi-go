package durable

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	pi "github.com/gonnafaraway/pi-go"
)

// start and the idle transition both hold h.mu. A submission cannot slip
// between an empty inbox check and the last worker leaving a conversation.
func (h *Harness) start(s *checkpoint) {
	if h.running[s.ID] != nil || len(s.Queue)+len(s.Active) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(h.ctx)
	h.running[s.ID] = cancel
	h.wg.Go(func() { h.work(ctx, s.ID) })
}

// Abort withdraws queued messages and requests cancellation of active work.
func (c Conversation) Abort() error {
	_, _, err := c.abort()
	return err
}

// AbortAndWait returns the withdrawn inputs in queue order. It waits only for
// the submissions active at cancellation. Later messages can run normally.
func (c Conversation) AbortAndWait(ctx context.Context) ([]Input, error) {
	inputs, active, err := c.abort()
	if err != nil {
		return nil, err
	}
	for _, id := range active {
		if _, err := c.Submission(id).Wait(ctx); err != nil {
			return inputs, err
		}
	}
	return inputs, nil
}

func (c Conversation) abort() ([]Input, []string, error) {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.options.ReadOnly {
		return nil, nil, ErrReadOnly
	}
	s, err := h.read(c.id)
	if err != nil {
		return nil, nil, err
	}
	if len(s.Active)+len(s.Queue) == 0 {
		return nil, nil, ErrIdle
	}
	inputs := make([]Input, 0, len(s.Queue))
	for _, req := range s.Queue {
		inputs = append(inputs, req.Input)
		s.Results[req.ID] = Result{ID: req.ID, Status: "withdrawn", Reason: "aborted"}
		delete(s.Signals, req.ID)
	}
	s.Queue = nil
	s.Aborting = len(s.Active) > 0
	if err := h.commit(s); err != nil {
		return nil, nil, err
	}
	if s.Aborting {
		if cancel := h.running[c.id]; cancel != nil {
			cancel()
		} else {
			h.start(s)
		}
	}
	return inputs, s.Active, nil
}

func (s *checkpoint) admit(req request) {
	blocks := []pi.Block{{Type: "text", Text: req.Input.Text}}
	blocks = append(blocks, req.Input.Images...)
	s.Messages = append(s.Messages, pi.Message{Role: "user", Content: blocks, Timestamp: time.Now().UnixMilli()})
	if len(s.Active) == 0 {
		s.Trace = req.Input.Carrier
	}
	s.Active = append(s.Active, req.ID)
}

func (s *checkpoint) finish(answer *pi.Message, reason string) {
	status := "done"
	if answer == nil {
		status = "unanswered"
	}
	for _, id := range s.Active {
		s.Results[id] = Result{ID: id, Status: status, Answer: answer, Reason: reason}
		delete(s.Signals, id)
	}
	s.Aborting = false
	s.Active = nil
	s.Trace = nil
	s.Pending = nil
	s.Turns = 0
	s.Attempts = 0
	s.Phase = ""
}

func (s *checkpoint) result(blocks []pi.Block, err error) {
	b := s.Pending[0]
	if err != nil {
		blocks = []pi.Block{{Type: "text", Text: err.Error()}}
	}
	s.Messages = append(
		s.Messages,
		pi.Message{
			Role:       "toolResult",
			ToolCallID: b.ID,
			ToolName:   b.Name,
			Content:    blocks,
			IsError:    err != nil,
			Timestamp:  time.Now().UnixMilli(),
		},
	)
	s.Pending = s.Pending[1:]
	s.Phase = ""
	s.Attempts = 0
}

func (s *checkpoint) response(m pi.Message, err error) {
	if err != nil {
		s.finish(nil, err.Error())
		return
	}
	if len(m.Content) == 0 {
		s.finish(nil, "empty model response")
		return
	}
	m.Role = "assistant"
	m.Timestamp = time.Now().UnixMilli()
	truncated := m.StopReason == "length"
	if !truncated {
		m.StopReason = "stop"
	}
	for _, b := range m.Content {
		if b.Type == "toolCall" {
			s.Pending = append(s.Pending, b)
			if !truncated {
				m.StopReason = "toolUse"
			}
		}
	}
	s.Messages = append(s.Messages, m)
	if u := m.Usage; u != nil {
		s.Usage.Input += u.Input
		s.Usage.Output += u.Output
		s.Usage.TotalTokens += u.TotalTokens
		s.Usage.CacheRead += u.CacheRead
		s.Usage.CacheWrite += u.CacheWrite
		s.Usage.CacheWrite1h += u.CacheWrite1h
		if u.Cost != nil {
			if s.Usage.Cost == nil {
				s.Usage.Cost = new(pi.Cost)
			}
			s.Usage.Cost.Input += u.Cost.Input
			s.Usage.Cost.Output += u.Cost.Output
			s.Usage.Cost.CacheRead += u.Cost.CacheRead
			s.Usage.Cost.CacheWrite += u.Cost.CacheWrite
			s.Usage.Cost.Total += u.Cost.Total
		}
	}
	s.Turns++
	s.Phase = ""
	s.Attempts = 0
	if truncated {
		if len(s.Pending) == 0 {
			s.finish(nil, "response reached the output token limit")
			return
		}
		for len(s.Pending) > 0 {
			s.result(nil, errors.New("tool skipped at output token limit, re-issue with complete arguments"))
		}
		return
	}
	if len(s.Pending) == 0 {
		s.finish(&m, "")
	}
}

func (h *Harness) work(ctx context.Context, id string) {
	h.mu.Lock()
	defer func() {
		h.running[id]()
		delete(h.running, id)
		h.mu.Unlock()
	}()
	for {
		s, err := h.read(id)
		if err != nil {
			return
		}
		if len(s.Active) == 0 {
			if len(s.Queue) == 0 {
				return
			}
			s.admit(s.Queue[0])
			s.Queue = s.Queue[1:]
		}
		if s.Aborting || ctx.Err() != nil {
			for len(s.Pending) > 0 {
				s.result(nil, context.Canceled)
			}
			s.finish(nil, "aborted")
			if h.commit(s) == nil && len(s.Queue) > 0 {
				h.running[id]()
				ctx, h.running[id] = context.WithCancel(h.ctx)
				continue
			}
			return
		}
		if len(s.Pending) > 0 {
			call := s.Pending[0]
			if s.Phase == "tool" &&
				(h.options.ReplaySafe == nil || !h.options.ReplaySafe(call.Name) || s.Attempts >= h.options.RestartLimit) {
				reason := "interrupted"
				if s.Attempts >= h.options.RestartLimit {
					reason = "restart_limit"
				}
				s.result(nil, errors.New(reason))
				if h.commit(s) != nil {
					return
				}
				continue
			}
			s.Phase = "tool"
			s.Attempts++
			if h.commit(s) != nil {
				return
			}
			h.mu.Unlock()
			blocks, callErr := phase(
				withSubmission(ctx, h.Conversation(id).Submission(s.Active[0])),
				s,
				"pi.tool",
				func(child context.Context) ([]pi.Block, error) { return h.invoke(child, call) },
			)
			h.mu.Lock()
			if h.closed || h.failed != nil {
				return
			}
			s, err = h.read(id)
			if err != nil {
				return
			}
			if s.Aborting {
				continue
			}
			s.result(blocks, callErr)
		} else {
			if s.Turns >= h.options.TurnLimit || s.Attempts >= h.options.RestartLimit {
				reason := "turn_limit"
				if s.Attempts >= h.options.RestartLimit {
					reason = "restart_limit"
				}
				s.finish(nil, reason)
				if h.commit(s) != nil {
					return
				}
				continue
			}
			if s.Turns > 0 && s.Phase == "" {
				s.Queue = slices.DeleteFunc(s.Queue, func(r request) bool {
					if r.Input.WhenBusy != "steer" {
						return false
					}
					s.admit(r)
					return true
				})
			}
			s.Phase = "model"
			s.Attempts++
			if h.commit(s) != nil {
				return
			}
			h.mu.Unlock()
			answer, modelErr := phase(
				withSubmission(ctx, h.Conversation(id).Submission(s.Active[0])),
				s,
				"pi.generation",
				func(child context.Context) (pi.Message, error) { return h.generate(child, s.Messages[s.ContextStart:]) },
			)
			h.mu.Lock()
			if h.closed || h.failed != nil {
				return
			}
			s, err = h.read(id)
			if err != nil {
				return
			}
			if s.Aborting {
				continue
			}
			s.response(answer, modelErr)
		}
		if h.commit(s) != nil {
			return
		}
	}
}

func (h *Harness) generate(ctx context.Context, messages []pi.Message) (answer pi.Message, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("model panicked")
		}
	}()
	if h.options.Model == nil {
		return answer, errors.New("missing model")
	}
	var defs []pi.Tool
	if h.options.Tools != nil {
		defs = h.options.Tools.Definitions()
	}
	return h.options.Model.Complete(ctx, messages, defs, func(string) {})
}

func (h *Harness) invoke(ctx context.Context, b pi.Block) (blocks []pi.Block, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("tool panicked")
		}
	}()
	tools := h.options.Tools
	if tools == nil || !slices.ContainsFunc(tools.Definitions(), func(def pi.Tool) bool { return def.Name == b.Name }) {
		return nil, fmt.Errorf("tool %q unavailable", b.Name)
	}
	b, err = h.validators.Validate(tools.Definitions(), b)
	if err != nil {
		return nil, err
	}
	if rich, ok := tools.(interface {
		ExecuteCall(context.Context, pi.Block) ([]pi.Block, error)
	}); ok {
		return rich.ExecuteCall(ctx, b)
	}
	if rich, ok := tools.(pi.ContentTools); ok {
		return rich.ExecuteContent(ctx, b.Name, b.Arguments)
	}
	text, err := tools.Execute(ctx, b.Name, b.Arguments)
	return []pi.Block{{Type: "text", Text: text}}, err
}
