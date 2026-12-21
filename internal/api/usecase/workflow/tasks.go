// Package workflow validates and runs versioned task transitions independently of scheduling and storage.
package workflow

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

// Registry validates definitions and takes a private copy of each phase map.
func Registry(definitions []TaskDefinition) (map[string]TaskDefinition, error) {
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

// Invoke runs one transition, migration or abort handler. The caller owns persistence.
func Invoke(ctx context.Context, d TaskDefinition, state *TaskState, aborting bool) (step TaskStep, err error) {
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
