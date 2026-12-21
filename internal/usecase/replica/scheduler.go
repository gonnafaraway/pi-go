package replica

import (
	"cmp"
	"errors"
	"sync"
	"time"
)

// FlushOptions sets the delays for normal commits, urgent commits and retries.
// Zero durations select the defaults. Flush returns an error only when retrying
// makes sense. Handle conflicts and permanent refusals in the callback.
type FlushOptions struct {
	Flush    func() error
	OnError  func(error)
	Interval time.Duration
	Urgent   time.Duration
	Retry    time.Duration
	MaxRetry time.Duration
}

// FlushScheduler serializes uploads without keeping an idle worker alive.
// Callbacks can call Notify. Close waits for callbacks, so call it elsewhere.
type FlushScheduler struct {
	opts FlushOptions

	mu      sync.Mutex
	timer   *time.Timer
	due     time.Time
	running chan struct{}
	pending time.Time
	backoff time.Duration
	closed  bool

	closeOnce sync.Once
	closeErr  error
}

func NewFlushScheduler(opts FlushOptions) (*FlushScheduler, error) {
	if opts.Flush == nil {
		return nil, errors.New("missing flush callback")
	}
	if min(opts.Interval, opts.Urgent, opts.Retry, opts.MaxRetry) < 0 {
		return nil, errors.New("negative flush delay")
	}
	opts.Interval = cmp.Or(opts.Interval, 5*time.Second)
	opts.Urgent = cmp.Or(opts.Urgent, 200*time.Millisecond)
	opts.Retry = cmp.Or(opts.Retry, time.Second)
	opts.MaxRetry = cmp.Or(opts.MaxRetry, time.Minute)
	return &FlushScheduler{opts: opts}, nil
}

// Notify schedules the earliest requested flush. Commits during a retry
// delay join that attempt without bringing its deadline forward.
func (s *FlushScheduler) Notify(urgent bool) {
	delay := s.opts.Interval
	if urgent {
		delay = s.opts.Urgent
	}
	due := time.Now().Add(delay)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.running != nil {
		if s.pending.IsZero() || due.Before(s.pending) {
			s.pending = due
		}
		return
	}
	if s.timer != nil && (s.backoff > 0 || !due.Before(s.due)) {
		return
	}
	s.arm(due)
}

// The mutex protects both the deadline and the timer. Stop may race with
// an expired timer, so run checks the deadline before starting any work.
func (s *FlushScheduler) arm(due time.Time) {
	if s.timer != nil {
		s.timer.Stop()
	}
	s.due = due
	s.timer = time.AfterFunc(time.Until(due), func() { s.run(due) })
}

func (s *FlushScheduler) run(due time.Time) {
	s.mu.Lock()
	if s.closed || s.timer == nil || s.due != due {
		s.mu.Unlock()
		return
	}
	s.timer = nil
	s.running = make(chan struct{})
	s.mu.Unlock()

	err := s.opts.Flush()
	if err != nil && s.opts.OnError != nil {
		s.opts.OnError(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.running)
	s.running = nil
	if s.closed {
		return
	}
	next := s.pending
	s.pending = time.Time{}
	if err == nil {
		s.backoff = 0
	} else {
		s.backoff = s.nextBackoff()
		next = time.Now().Add(s.backoff)
	}
	if !next.IsZero() {
		s.arm(next)
	}
}

func (s *FlushScheduler) nextBackoff() time.Duration {
	if s.backoff == 0 {
		return min(s.opts.Retry, s.opts.MaxRetry)
	}
	// Cap before doubling to avoid duration overflow.
	if s.backoff > s.opts.MaxRetry/2 {
		return s.opts.MaxRetry
	}
	return s.backoff * 2
}

// Close stops the timer and flushes once after any active upload. All
// callers receive the final error. No retry is scheduled after Close.
func (s *FlushScheduler) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		if s.timer != nil {
			s.timer.Stop()
			s.timer = nil
		}
		running := s.running
		s.mu.Unlock()

		if running != nil {
			<-running
		}
		s.closeErr = s.opts.Flush()
	})
	return s.closeErr
}
