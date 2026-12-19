package chat

import (
	"errors"
	"slices"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Input struct {
	Text   string
	Images []agent.Block
}

type Pending struct {
	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`
}

// Queue receives input concurrently while one conversation consumes it.
type Queue struct {
	mu                       sync.Mutex
	steering, follow         []Input
	allSteering, allFollowUp bool
}

func (q *Queue) Add(text string, followUp bool) error {
	return q.AddInput(Input{Text: text}, followUp)
}

func (q *Queue) AddInput(input Input, followUp bool) error {
	input.Images = slices.Clone(input.Images)
	if input.Text == "" {
		return errors.New("empty prompt")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if followUp {
		q.follow = append(q.follow, input)
	} else {
		q.steering = append(q.steering, input)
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
	return mode(q.allSteering), mode(q.allFollowUp), len(q.steering) + len(q.follow)
}

// Snapshot returns the queued texts in dispatch order within each mode.
func (q *Queue) Snapshot() Pending {
	q.mu.Lock()
	defer q.mu.Unlock()
	return Pending{Steering: texts(q.steering), FollowUp: texts(q.follow)}
}

func (q *Queue) Clear() Pending {
	q.mu.Lock()
	defer q.mu.Unlock()
	old := Pending{Steering: texts(q.steering), FollowUp: texts(q.follow)}
	q.steering = nil
	q.follow = nil
	return old
}

func texts(batch []Input) []string {
	values := make([]string, len(batch))
	for i, v := range batch {
		values[i] = v.Text
	}
	return values
}

func (q *Queue) Next(idle bool) []string { return texts(q.NextInputs(idle)) }
func (q *Queue) NextInputs(idle bool) []Input {
	q.mu.Lock()
	defer q.mu.Unlock()
	list, all := &q.steering, q.allSteering
	if idle && len(*list) == 0 {
		list, all = &q.follow, q.allFollowUp
	}
	n := len(*list)
	if !all {
		n = min(1, n)
	}
	batch := (*list)[:n:n]
	*list = (*list)[n:]
	return batch
}
