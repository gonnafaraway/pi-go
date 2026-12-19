package chat

import (
	"errors"
	"sync"
)

type Pending struct {
	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`
}

// Queue receives input concurrently while one conversation consumes it.
type Queue struct {
	mu                       sync.Mutex
	pending                  Pending
	allSteering, allFollowUp bool
}

func (q *Queue) Add(text string, followUp bool) error {
	if text == "" {
		return errors.New("empty prompt")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if followUp {
		q.pending.FollowUp = append(q.pending.FollowUp, text)
	} else {
		q.pending.Steering = append(q.pending.Steering, text)
	}
	return nil
}

func (q *Queue) SetMode(followUp bool, mode string) error {
	if mode != "all" && mode != "one-at-a-time" {
		return errors.New("expected all or one-at-a-time")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if followUp {
		q.allFollowUp = mode == "all"
	} else {
		q.allSteering = mode == "all"
	}
	return nil
}

func mode(all bool) string {
	if all {
		return "all"
	}
	return "one-at-a-time"
}

func (q *Queue) State() (steer, follow string, count int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return mode(q.allSteering), mode(q.allFollowUp), len(q.pending.Steering) + len(q.pending.FollowUp)
}

func (q *Queue) Clear() Pending {
	q.mu.Lock()
	defer q.mu.Unlock()
	old := q.pending
	q.pending = Pending{}
	if old.Steering == nil {
		old.Steering = []string{}
	}
	if old.FollowUp == nil {
		old.FollowUp = []string{}
	}
	return old
}

func (q *Queue) Next(idle bool) []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	list, all := &q.pending.Steering, q.allSteering
	if idle && len(*list) == 0 {
		list, all = &q.pending.FollowUp, q.allFollowUp
	}
	n := len(*list)
	if !all {
		n = min(1, n)
	}
	batch := (*list)[:n:n]
	*list = (*list)[n:]
	return batch
}
