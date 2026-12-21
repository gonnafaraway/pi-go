package durable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"
)

// TaskDefinition registers a versioned state machine. A handler can run again
// after interruption. Commit a new phase before starting a different effect.
type TaskDefinition struct {
	Name    string
	Version int
	Initial string
	Phases  map[string]TaskHandler
	Migrate func(TaskState) (TaskState, error)
	Abort   func(context.Context, TaskState) error
}

// TaskInput schedules work without adding a user or assistant message.
type TaskInput struct {
	Kind string
	Data json.RawMessage
}

type TaskState struct {
	Version int
	Phase   string
	Input   json.RawMessage
	State   json.RawMessage
}

type TaskHandler func(context.Context, TaskState) (TaskStep, error)

// A successful invocation returns either Next and optional State, or a JSON
// Output. Use json.RawMessage("null") to complete without a return value.
type TaskStep struct {
	Next   string
	State  json.RawMessage
	Output json.RawMessage
}

type taskRecord struct {
	Kind string
	TaskState
	Output json.RawMessage `json:",omitempty"`
}

func taskRegistry(definitions []TaskDefinition) (map[string]TaskDefinition, error) {
	registry := make(map[string]TaskDefinition, len(definitions))
	for _, d := range definitions {
		if d.Name == "" || !utf8.ValidString(d.Name) || strings.Contains(d.Name, "/") ||
			d.Version < 1 || d.Phases[d.Initial] == nil {
			return nil, fmt.Errorf("invalid task definition %q", d.Name)
		}
		if _, exists := registry[d.Name]; exists {
			return nil, fmt.Errorf("duplicate task %q", d.Name)
		}
		for name, handler := range d.Phases {
			if name == "" || !utf8.ValidString(name) || handler == nil {
				return nil, fmt.Errorf("invalid phase in %q", d.Name)
			}
		}
		d.Phases = maps.Clone(d.Phases)
		registry[d.Name] = d
	}
	return registry, nil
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

func (d TaskDefinition) invoke(ctx context.Context, state *TaskState, aborting bool) (step TaskStep, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("task handler panicked")
		}
	}()
	if aborting {
		if d.Abort != nil {
			err = d.Abort(ctx, *state)
		}
		return step, err
	}
	if state.Version != d.Version {
		if state.Version > d.Version || d.Migrate == nil {
			return step, fmt.Errorf("unsupported task version %d", state.Version)
		}
		next, err := d.Migrate(*state)
		if err != nil {
			return step, err
		}
		if next.Version != d.Version || d.Phases[next.Phase] == nil ||
			(len(next.Input) > 0 && !json.Valid(next.Input)) || (len(next.State) > 0 && !json.Valid(next.State)) {
			return step, errors.New("invalid task migration")
		}
		*state = next
		return TaskStep{Next: next.Phase, State: next.State}, nil
	}
	handler := d.Phases[state.Phase]
	if handler == nil {
		return step, fmt.Errorf("unknown task phase %q", state.Phase)
	}
	step, err = handler(ctx, *state)
	if err != nil {
		return step, err
	}
	switch {
	case step.Next != "":
		if d.Phases[step.Next] == nil || len(step.Output) > 0 || len(step.State) > 0 && !json.Valid(step.State) {
			return TaskStep{}, errors.New("invalid task transition")
		}
	case len(step.State) > 0 || !json.Valid(step.Output):
		return TaskStep{}, errors.New("invalid task output")
	}
	return step, nil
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
	step, callErr := phase(withSubmission(ctx, sub), s, d.Name, func(child context.Context) (TaskStep, error) {
		return d.invoke(child, &state, aborting)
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
		next.Task.TaskState = TaskState{Version: d.Version, Phase: step.Next, Input: state.Input, State: step.State}
		next.Attempts = 0
	default:
		next.Task.Output = step.Output
		next.finish(nil, "")
	}
	return h.commit(next) == nil
}
