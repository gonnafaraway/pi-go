package durable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/workflow"
)

type taskRecord struct {
	Kind string
	workflow.TaskState
	Output json.RawMessage `json:",omitempty"`
}

func (h *Harness) validateTask(in Input) error {
	if in.Task == nil {
		return nil
	}
	if _, ok := h.tasks[in.Task.Kind]; !ok {
		return fmt.Errorf("unregistered task %q", in.Task.Kind)
	}
	if in.Text != "" || len(in.Images) > 0 || in.WhenBusy == "steer" {
		return errors.New("a task cannot carry chat messages or steer an active turn")
	}
	if len(in.Task.Data) > 0 && !json.Valid(in.Task.Data) {
		return errors.New("invalid task input")
	}
	return nil
}

// runTask is entered with the scheduler lock. Reserve an attempt before
// invoking user code, then re-read the record to preserve concurrent signals,
// child links, queue entries and cancellation.
func (h *Harness) runTask(ctx context.Context, s *checkpoint) bool {
	d, ok := h.tasks[s.Task.Kind]
	if !ok {
		h.fail(fmt.Errorf("unregistered task %q in %q", s.Task.Kind, s.ID))
		return false
	}
	if s.Task.Version == 0 {
		s.Task.Version, s.Task.Phase = d.Version, d.Initial
	}
	aborting := s.Aborting
	if aborting && s.Phase != "task_abort" {
		s.Phase, s.Attempts = "task_abort", 0
		s.Sleep = nil
	} else if !aborting {
		s.Phase = "task"
	}
	if s.Attempts >= h.options.RestartLimit || (!aborting && s.Turns >= h.options.TurnLimit) {
		if aborting {
			s.AbortReason = "abort_restart_limit"
			s.Task = nil
		} else if s.Attempts >= h.options.RestartLimit {
			s.finish(nil, "restart_limit")
		} else {
			s.finish(nil, "turn_limit")
		}
		return h.commit(s) == nil
	}
	s.Attempts++
	if h.commit(s) != nil {
		return false
	}
	state := s.Task.TaskState
	sub := h.Conversation(s.ID).Submission(s.Active[0])
	h.mu.Unlock()
	step, callErr := phase(withSubmission(ctx, sub), s, d.Name, func(child context.Context) (workflow.TaskStep, error) {
		return workflow.Invoke(child, d, &state, aborting)
	})
	h.mu.Lock()
	next, err := h.read(s.ID)
	if err != nil {
		return false
	}
	switch {
	case aborting:
		if callErr != nil {
			next.AbortReason = "abort: " + callErr.Error()
		}
		next.Task = nil
	case next.Aborting:
		return true
	case next.Sleep != nil && errors.Is(callErr, ErrSuspended):
		return true
	case callErr != nil:
		next.finish(nil, callErr.Error())
	case step.Next != "":
		next.Sleep = nil
		if next.Task.Version == d.Version {
			next.Wakes = nil
			next.Turns++
			state.Input = next.Task.Input
		}
		next.Task.TaskState = workflow.TaskState{
			Version: d.Version,
			Phase:   step.Next,
			Input:   state.Input,
			State:   step.State,
		}
		next.Attempts = 0
	default:
		next.Task.Output = step.Output
		next.finish(nil, "")
	}
	return h.commit(next) == nil
}
