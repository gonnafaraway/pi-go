package llm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RetryPolicy separates transport retries from agent-level attempts.
type RetryPolicy struct {
	MaxRetries               int
	BaseDelay, MaxAgentDelay time.Duration
	ProviderRetries          int
	MaxRetryDelay            time.Duration
}
type statusError struct {
	strictLimit bool
	message     string
	status      int
	delay       time.Duration
}

func (e *statusError) Error() string { return e.message }

func retryAfter(h http.Header, now time.Time) time.Duration {
	parse := func(s string, unit time.Duration) (time.Duration, bool) {
		n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || !(n >= 0) || n >= float64(1<<63-1)/float64(unit) {
			return 0, false
		}
		return time.Duration(n * float64(unit)), true
	}
	if d, ok := parse(h.Get("Retry-After-Ms"), time.Millisecond); ok {
		return d
	}
	raw := h.Get("Retry-After")
	if d, ok := parse(raw, time.Second); ok {
		return d
	}
	if t, err := http.ParseTime(raw); err == nil {
		return max(0, t.Sub(now))
	}
	return 0
}

func backoff(attempt int, base, limit time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	for i := 1; i < attempt; i++ {
		if base > time.Duration(1<<62-1) {
			base = time.Duration(1<<63 - 1)
			break
		}
		base *= 2
	}
	if limit > 0 {
		return min(limit, base)
	}
	return base
}

func transient(err error) bool {
	var interrupted *interruptedResponseError
	if errors.As(err, &interrupted) {
		return false
	}
	var response *statusError
	if errors.As(err, &response) {
		return response.status == 408 || response.status == 409 || response.status == 429 ||
			response.status >= 500 && response.status < 600
	}
	var network net.Error
	return errors.As(err, &network) && network.Timeout() && !errors.Is(err, context.Canceled)
}

func (c Client) RetryDelay(err error, attempt int) (time.Duration, int, bool) {
	p := c.Policy
	if p == nil || c.DisableRetry || attempt < 1 || attempt > p.MaxRetries || !transient(err) {
		return 0, 0, false
	}
	delay := backoff(attempt, p.BaseDelay, p.MaxAgentDelay)
	var response *statusError
	if errors.As(err, &response) {
		if p.MaxRetryDelay > 0 && response.delay > p.MaxRetryDelay ||
			p.MaxAgentDelay > 0 && response.delay > p.MaxAgentDelay {
			return 0, 0, false
		}
		delay = max(delay, response.delay)
	}
	return delay, p.MaxRetries, true
}

func (c Client) WaitRetry(ctx context.Context, d time.Duration) error { return c.Retry.wait(ctx, d) }

func (c Client) providerDelay(err error, attempt int) (time.Duration, bool) {
	if !transient(err) {
		return 0, false
	}
	maxAttempts, limit := 2, time.Minute
	if c.Policy != nil {
		maxAttempts = c.Policy.ProviderRetries
		limit = c.Policy.MaxRetryDelay
	} else if c.DisableRetry {
		return 0, false
	}
	if attempt > maxAttempts {
		return 0, false
	}
	delay := backoff(attempt, time.Second, limit)
	var response *statusError
	if errors.As(err, &response) {
		if limit > 0 && response.delay > limit {
			return 0, false
		}
		if response.delay > 0 {
			delay = response.delay
		}
	}
	return delay, true
}

func (c Client) responseError(resp *http.Response, msg []byte) error {
	return &statusError{
		message:     fmt.Sprintf("%s: %s: %s", c.Provider, resp.Status, msg),
		status:      resp.StatusCode,
		delay:       retryAfter(resp.Header, time.Now()),
		strictLimit: c.strictLimitResponse(resp, msg),
	}
}
