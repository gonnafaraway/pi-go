package llm

import (
	"context"
	"errors"
	"sync"
	"time"
)

// RetryControl cancels only the current backoff, never the next request.
type RetryControl struct {
	mu           sync.Mutex
	stop         context.CancelFunc
	strictLimits map[string]bool
}

func (r *RetryControl) Abort() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		r.stop()
	}
}

func (r *RetryControl) wait(ctx context.Context, d time.Duration) error {
	delay, cancel := context.WithCancel(ctx)
	defer cancel()
	if r != nil {
		r.mu.Lock()
		r.stop = cancel
		r.mu.Unlock()
		defer func() { r.mu.Lock(); r.stop = nil; r.mu.Unlock() }()
	}
	select {
	case <-delay.Done():
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("retry cancelled")
	case <-time.After(d):
		return nil
	}
}
