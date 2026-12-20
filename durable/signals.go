package durable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type submissionKey struct{}

func withSubmission(ctx context.Context, sub Submission) context.Context {
	return context.WithValue(ctx, submissionKey{}, sub)
}

// CurrentSubmission returns the leading submission in a model or tool call.
// Steering messages join that submission without changing its identity.
func CurrentSubmission(ctx context.Context) (Submission, bool) {
	sub, ok := ctx.Value(submissionKey{}).(Submission)
	return sub, ok
}

type SignalResult string

const (
	SignalDelivered SignalResult = "delivered"
	SignalDuplicate SignalResult = "duplicate"
	SignalInvalid   SignalResult = "invalid"
	SignalClosed    SignalResult = "closed"
	SignalNotFound  SignalResult = "not_found"
)

var (
	ErrSignalExpired = errors.New("signal deadline expired")
	ErrSignalClosed  = errors.New("signal target closed")
	ErrSignalInvalid = errors.New("invalid signal")
)

// Signal is a versioned JSON value delivered to one pending submission.
type Signal[T any] struct {
	name     string
	version  int
	validate func(T) error
	migrate  func(json.RawMessage, int) (T, error)
}

type signalMemo struct {
	Value    json.RawMessage `json:"value,omitempty"`
	Version  int             `json:"version,omitempty"`
	Deadline int64           `json:"deadline,omitempty"`
	Expired  bool            `json:"expired,omitempty"`
}

// DefineSignal creates a reusable signal. A nil validator accepts any JSON
// value representable as T. Names are shared across versions of a signal.
func DefineSignal[T any](name string, version int, validate func(T) error) (Signal[T], error) {
	if name == "" || !utf8.ValidString(name) || strings.Contains(name, "/") || version < 1 {
		return Signal[T]{}, ErrSignalInvalid
	}
	return Signal[T]{name: name, version: version, validate: validate}, nil
}

// WithMigration returns a copy able to read older stored values.
func (s Signal[T]) WithMigration(migrate func(json.RawMessage, int) (T, error)) Signal[T] {
	s.migrate = migrate
	return s
}

func (s Signal[T]) decode(m signalMemo) (T, error) {
	var v T
	var err error
	switch {
	case m.Version == s.version:
		err = json.Unmarshal(m.Value, &v)
	case s.migrate != nil && m.Version > 0 && m.Version < s.version:
		v, err = s.migrate(m.Value, m.Version)
	default:
		err = fmt.Errorf("unsupported version %d of %q", m.Version, s.name)
	}
	if err == nil && s.validate != nil {
		err = s.validate(v)
	}
	if err != nil {
		var zero T
		return zero, errors.Join(ErrSignalInvalid, err)
	}
	return v, nil
}

func (s Signal[T]) key(key string) (string, error) {
	if s.name == "" || key == "" || !utf8.ValidString(key) {
		return "", ErrSignalInvalid
	}
	return "pi.signal." + s.name + "/" + key, nil
}

// Deliver persists the first valid value. Delivery does not require the
// worker to already be waiting and never starts a stopped worker.
func (s Signal[T]) Deliver(target Submission, key string, value T) (SignalResult, error) {
	name, err := s.key(key)
	if err != nil {
		return SignalInvalid, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return SignalInvalid, nil
	}
	next := signalMemo{Value: raw, Version: s.version}
	if _, err := s.decode(next); err != nil {
		return SignalInvalid, nil
	}
	h := target.conversation.h
	if h == nil {
		return SignalNotFound, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := target.signalTarget()
	switch {
	case errors.Is(err, ErrNotFound):
		return SignalNotFound, nil
	case errors.Is(err, ErrSignalClosed):
		return SignalClosed, nil
	case err != nil:
		return "", err
	}
	result, changed := state.deliver(target.id, name, next)
	if changed {
		if err := h.commit(state); err != nil {
			return "", err
		}
	}
	return result, nil
}

// deliver only edits the supplied checkpoint. Its caller owns the transaction.
func (s *checkpoint) deliver(id, name string, next signalMemo) (SignalResult, bool) {
	m := s.Signals[id][name]
	switch {
	case len(m.Value) > 0:
		return SignalDuplicate, false
	case m.Expired:
		return SignalClosed, false
	case m.due():
		s.putSignal(id, name, signalMemo{Expired: true})
		return SignalClosed, true
	default:
		s.putSignal(id, name, next)
		return SignalDelivered, true
	}
}

// signalTarget runs under the harness lock. User-provided
// decoding, migration and validation always run outside the critical section.
func (s Submission) signalTarget() (*checkpoint, error) {
	h := s.conversation.h
	if h.options.ReadOnly {
		return nil, ErrReadOnly
	}
	state, err := h.read(s.conversation.id)
	if err != nil {
		return nil, err
	}
	return state, state.checkSignalTarget(s.id)
}

func (state *checkpoint) checkSignalTarget(id string) error {
	result, ok := state.Results[id]
	if !ok {
		return ErrNotFound
	}
	if result.Status != "pending" || ((state.Aborting || state.Outcome != nil) && slices.Contains(state.Active, id)) {
		return ErrSignalClosed
	}
	return nil
}

func (state *checkpoint) putSignal(id, name string, m signalMemo) {
	if state.Signals == nil {
		state.Signals = make(map[string]map[string]signalMemo)
	}
	if state.Signals[id] == nil {
		state.Signals[id] = make(map[string]signalMemo)
	}
	state.Signals[id][name] = m
}

func (m signalMemo) due() bool {
	return m.Deadline != 0 && time.Now().UnixMilli() >= m.Deadline
}

func (s Submission) observeSignal(name string, deadline time.Time) (signalMemo, <-chan struct{}, error) {
	h := s.conversation.h
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := s.signalTarget()
	if err != nil {
		return signalMemo{}, nil, err
	}
	m, ok := state.Signals[s.id][name]
	if len(m.Value) > 0 || m.Expired {
		return m, nil, nil
	}
	if !ok && !deadline.IsZero() {
		m.Deadline = deadline.UnixMilli()
	}
	if m.due() || (!ok && !deadline.IsZero() && !deadline.After(time.Now())) {
		m = signalMemo{Expired: true}
	}
	if !ok || m.Expired {
		state.putSignal(s.id, name, m)
		if err := h.commit(state); err != nil {
			return signalMemo{}, nil, err
		}
	}
	return m, h.changed, nil
}

// Wait returns the same committed value on replay. The first wait sets the
// shared deadline (zero for no deadline). Context cancellation only detaches
// this waiter. Keys are released when the submission settles.
func (s Signal[T]) Wait(ctx context.Context, target Submission, key string, deadline time.Time) (T, error) {
	var zero T
	name, err := s.key(key)
	if err != nil {
		return zero, err
	}
	if target.conversation.h == nil {
		return zero, ErrNotFound
	}
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		m, changed, err := target.observeSignal(name, deadline)
		if err != nil {
			return zero, err
		}
		if m.Expired {
			return zero, ErrSignalExpired
		}
		if len(m.Value) > 0 {
			return s.decode(m)
		}
		var timeout <-chan time.Time
		if m.Deadline != 0 {
			timeout = time.After(time.Until(time.UnixMilli(m.Deadline)))
		}
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-changed:
		case <-timeout:
		}
	}
}
