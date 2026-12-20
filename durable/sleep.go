package durable

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// SignalKey identifies a signal without exposing its value in the task graph.
type SignalKey struct {
	Signal string `json:"signal"`
	Key    string `json:"key"`
}

func (s Signal[T]) Key(key string) SignalKey {
	return SignalKey{Signal: s.name, Key: key}
}

func (k SignalKey) name() string { return "pi.signal." + k.Signal + "/" + k.Key }

type Wake struct {
	Reason string `json:"reason"`
	Signal string `json:"signal,omitempty"`
	Key    string `json:"key,omitempty"`
}

type sleepState struct {
	ID      string
	Until   int64       `json:",omitempty"`
	Signals []SignalKey `json:",omitempty"`
}

var (
	ErrSignalConsumed = errors.New("signal already woke a wait")
	ErrSuspended      = errors.New("submission suspended until wake")
	ErrReplayUnsafe   = errors.New("suspending a tool requires ReplaySafe")
)

// Sleep waits for the first available key in list order or an absolute
// deadline. Use a distinct, stable ID for each wait within a submission.
// Replaying that ID returns its recorded wake. Read the value with Signal.Wait.
func Sleep(ctx context.Context, id string, until time.Time, keys ...SignalKey) (Wake, error) {
	return sleep(ctx, id, until, keys, false)
}

// Suspend records the same wake as Sleep but lets the worker exit. Return
// ErrSuspended to the harness immediately. The model or replay-safe tool
// is entered again from its beginning once a signal or deadline is ready.
func Suspend(ctx context.Context, id string, until time.Time, keys ...SignalKey) (Wake, error) {
	return sleep(ctx, id, until, keys, true)
}

func sleep(ctx context.Context, id string, until time.Time, keys []SignalKey, suspend bool) (Wake, error) {
	sub, ok := CurrentSubmission(ctx)
	if !ok || id == "" || !utf8.ValidString(id) || len(keys) == 0 && until.IsZero() {
		return Wake{}, ErrSignalInvalid
	}
	for _, k := range keys {
		if k.Signal == "" || k.Key == "" || strings.Contains(k.Signal, "/") || !utf8.ValidString(k.Signal) ||
			!utf8.ValidString(k.Key) {
			return Wake{}, ErrSignalInvalid
		}
	}
	wait := sleepState{ID: id, Signals: keys}
	if !until.IsZero() {
		wait.Until = max(1, until.UnixMilli())
	}
	for {
		if err := ctx.Err(); err != nil {
			return Wake{}, err
		}
		wake, changed, deadline, err := sub.reserveWake(wait, suspend)
		if err != nil || wake.Reason != "" {
			return wake, err
		}
		if suspend {
			return Wake{}, ErrSuspended
		}
		waitForChange(ctx, changed, deadline)
	}
}

func waitForChange(ctx context.Context, changed <-chan struct{}, deadline int64) {
	var timer <-chan time.Time
	if deadline != 0 {
		timer = time.After(time.Until(time.UnixMilli(deadline)))
	}
	select {
	case <-ctx.Done():
	case <-changed:
	case <-timer:
	}
}

func (sub Submission) reserveWake(wait sleepState, suspend bool) (Wake, <-chan struct{}, int64, error) {
	h := sub.conversation.h
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := sub.signalTarget()
	if err != nil {
		return Wake{}, nil, 0, err
	}
	if len(state.Active) == 0 || state.Active[0] != sub.id {
		return Wake{}, nil, 0, ErrSignalClosed
	}
	if suspend && state.Phase == "tool" && !h.replayableTool(state) {
		return Wake{}, nil, 0, ErrReplayUnsafe
	}
	if wake, ok := state.Wakes[wait.ID]; ok {
		return wake, nil, 0, nil
	}
	register := state.Sleep == nil
	if register {
		for _, k := range wait.Signals {
			m := state.Signals[sub.id][k.name()]
			if m.Expired {
				return Wake{}, nil, 0, ErrSignalExpired
			}
			if m.Consumed {
				return Wake{}, nil, 0, ErrSignalConsumed
			}
		}
		state.Sleep = &wait
	} else if state.Sleep.ID != wait.ID || !slices.Equal(state.Sleep.Signals, wait.Signals) {
		return Wake{}, nil, 0, ErrSignalInvalid
	}
	deadline := state.Sleep.Until
	wake := state.nextWake()
	if wake.Reason != "" {
		state.recordWake(wake)
	}
	if register || wake.Reason != "" {
		if err := h.commit(state); err != nil {
			return Wake{}, nil, 0, err
		}
	}
	return wake, h.changed, deadline, nil
}

func (s *checkpoint) nextWake() Wake {
	wait := s.Sleep
	for _, k := range wait.Signals {
		m := s.Signals[s.Active[0]][k.name()]
		if len(m.Value) > 0 && !m.Consumed {
			return Wake{Reason: "signal", Signal: k.Signal, Key: k.Key}
		}
	}
	if !wait.due() {
		return Wake{}
	}
	if len(wait.Signals) == 0 {
		return Wake{Reason: "time"}
	}
	return Wake{Reason: "expired"}
}

func (s *checkpoint) recordWake(wake Wake) {
	id := s.Active[0]
	switch wake.Reason {
	case "signal":
		name := SignalKey{Signal: wake.Signal, Key: wake.Key}.name()
		m := s.Signals[id][name]
		m.Consumed = true
		s.putSignal(id, name, m)
	case "expired":
		for _, k := range s.Sleep.Signals {
			if len(s.Signals[id][k.name()].Value) == 0 {
				s.putSignal(id, k.name(), signalMemo{Expired: true})
			}
		}
	}
	if s.Wakes == nil {
		s.Wakes = make(map[string]Wake)
	}
	s.Wakes[s.Sleep.ID] = wake
	s.Sleep = nil
}

func (s *sleepState) due() bool { return s.Until != 0 && time.Now().UnixMilli() >= s.Until }

func (s *checkpoint) expiredSleepKey(id, name string) bool {
	return s.Sleep != nil && s.Active[0] == id && s.Sleep.due() &&
		slices.ContainsFunc(s.Sleep.Signals, func(k SignalKey) bool { return k.name() == name })
}
