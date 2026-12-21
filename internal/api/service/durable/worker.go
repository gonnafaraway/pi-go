package durable

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/workflow"
)

// start and the idle transition both hold h.mu. A submission cannot slip
// between an empty inbox check and the last worker leaving a conversation.
func (h *Harness) start(s *checkpoint) {
	if h.closed || h.failed != nil || h.running[s.ID] != nil || len(s.Queue)+len(s.Active) == 0 {
		return
	}
	timer, parked := h.parked[s.ID]
	if !s.Aborting && s.Outcome == nil && s.Sleep != nil &&
		(s.Phase == "model" || s.Task != nil || h.replayableTool(s)) &&
		s.nextWake().Reason == "" {
		if !parked {
			h.park(s)
		}
		return
	}
	if parked {
		if timer != nil {
			timer.Stop()
		}
		delete(h.parked, s.ID)
	}
	ctx, cancel := context.WithCancel(h.ctx)
	h.running[s.ID] = cancel
	h.wg.Go(func() { h.work(ctx, s.ID) })
}

func (s *checkpoint) admit(req request) {
	if task := req.Input.Task; task != nil {
		s.Task = &taskRecord{Kind: task.Kind, TaskState: workflow.TaskState{Input: task.Data}}
	} else {
		blocks := []agent.Block{{Type: "text", Text: req.Input.Text}}
		blocks = append(blocks, req.Input.Images...)
		s.Messages = append(s.Messages, agent.Message{Role: "user", Content: blocks, Timestamp: time.Now().UnixMilli()})
	}
	if len(s.Active) == 0 {
		s.Trace = req.Input.Carrier
		s.AbandonOnRestart = req.Input.AbandonOnRestart
	}
	if req.Input.Notify != nil {
		if s.Notify == nil {
			s.Notify = make(map[string]SubmissionNotify)
		}
		s.Notify[req.ID] = *req.Input.Notify
	}
	s.Active = append(s.Active, req.ID)
}

func (s *checkpoint) finish(answer *agent.Message, reason string) {
	for _, child := range s.Owned {
		if !child.Background && child.Owner == s.Active[0] {
			s.Outcome = &Result{Answer: answer, Reason: reason}
			s.Phase = "completing"
			return
		}
	}
	s.settle(answer, reason)
}

func (s *checkpoint) settle(answer *agent.Message, reason string) {
	s.Sleep = nil
	s.Wakes = nil
	s.Outcome = nil
	var output json.RawMessage
	if s.Task != nil && reason == "" {
		output = s.Task.Output
	}
	s.Task = nil
	status := "done"
	if answer == nil && len(output) == 0 {
		status = "unanswered"
	}
	for _, id := range s.Active {
		s.Results[id] = Result{ID: id, Status: status, Answer: answer, Reason: reason, Output: output}
		if target, ok := s.Notify[id]; ok {
			s.settlements = append(s.settlements, settlement{target: target, result: s.Results[id]})
			delete(s.Notify, id)
		}
		delete(s.Signals, id)
	}
	s.AbortReason = ""
	s.Aborting = false
	s.AbandonOnRestart = false
	s.Active = nil
	s.Trace = nil
	s.Pending = nil
	s.ToolState = nil
	s.Turns = 0
	s.Attempts = 0
	s.Phase = ""
}

func (s *checkpoint) result(blocks []agent.Block, err error) {
	s.Sleep = nil
	b := s.Pending[0]
	if err != nil {
		blocks = []agent.Block{{Type: "text", Text: err.Error()}}
	}
	s.Messages = append(
		s.Messages,
		agent.Message{
			Role:       "toolResult",
			ToolCallID: b.ID,
			ToolName:   b.Name,
			Content:    blocks,
			IsError:    err != nil,
			Timestamp:  time.Now().UnixMilli(),
		},
	)
	s.Pending = s.Pending[1:]
	s.ToolState = nil
	s.Phase = ""
	s.Attempts = 0
}

func (s *checkpoint) response(m agent.Message, err error) {
	s.Sleep = nil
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
	s.Usage.Add(m.Usage)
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
		if s.Aborting || s.Outcome != nil {
			ready, err := h.childrenReady(s)
			if err != nil {
				h.fail(fmt.Errorf("resume owned conversations: %w", err))
				return
			}
			if !ready {
				changed := h.changed
				h.mu.Unlock()
				select {
				case <-changed:
				case <-h.ctx.Done():
				}
				h.mu.Lock()
				continue
			}
			if !s.Aborting {
				s.settle(s.Outcome.Answer, s.Outcome.Reason)
				if h.commit(s) != nil {
					return
				}
				continue
			}
			if s.Task != nil {
				if !h.runTask(h.ctx, s) {
					return
				}
				continue
			}
			for len(s.Pending) > 0 {
				s.result(nil, context.Canceled)
			}
			s.settle(nil, cmp.Or(s.AbortReason, "aborted"))
			if h.commit(s) == nil && len(s.Queue) > 0 {
				h.running[id]()
				ctx, h.running[id] = context.WithCancel(h.ctx)
				continue
			}
			return
		}
		// After reopening, wait outside the model until the persisted
		// reservation is ready. Never replay a tool without explicit opt-in.
		replayTool := h.replayableTool(s)
		if s.Sleep != nil && (s.Phase == "model" || s.Task != nil || replayTool) {
			wake := s.nextWake()
			if wake.Reason == "" {
				h.park(s)
				return
			}
			s.recordWake(wake)
			s.Attempts = max(0, s.Attempts-1)
		}
		if s.Task != nil {
			if !h.runTask(ctx, s) {
				return
			}
			continue
		}
		if len(s.Pending) > 0 {
			call := s.Pending[0]
			if s.Phase == "tool" &&
				(!replayTool || s.Attempts >= h.options.RestartLimit) {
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
				func(child context.Context) ([]agent.Block, error) { return h.invoke(child, call, s.ToolState) },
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
			if s.Sleep != nil && errors.Is(callErr, ErrSuspended) {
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
				func(child context.Context) (agent.Message, error) {
					return h.generate(child, s.Messages[s.ContextStart:])
				},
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
			if s.Sleep != nil && errors.Is(modelErr, ErrSuspended) {
				continue
			}
			s.response(answer, modelErr)
		}
		if h.commit(s) != nil {
			return
		}
	}
}

func (h *Harness) generate(ctx context.Context, messages []agent.Message) (answer agent.Message, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("model panicked")
		}
	}()
	if h.options.Model == nil {
		return answer, errors.New("missing model")
	}
	var defs []agent.Tool
	if h.options.Tools != nil {
		defs = h.options.Tools.Definitions()
	}
	return h.options.Model.Complete(ctx, messages, defs, func(delta string) {
		if delta != "" {
			h.progress(ctx, Progress{Delta: delta})
		}
	})
}
