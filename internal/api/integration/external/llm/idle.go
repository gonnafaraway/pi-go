package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

var errHTTPIdle = fmt.Errorf("provider HTTP idle timeout: %w", context.DeadlineExceeded)

// Limit the wait for headers and each blocking read separately. Time spent
// decoding events or waiting for the UI must not consume the next read's budget.
type idleBody struct {
	io.ReadCloser
	ctx      context.Context
	cancel   context.CancelCauseFunc
	timer    *time.Timer
	interval time.Duration
}

func doWithIdleTimeout(client *http.Client, req *http.Request, interval time.Duration) (*http.Response, error) {
	if interval <= 0 {
		return client.Do(req)
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	timer := time.AfterFunc(interval, func() { cancel(errHTTPIdle) })
	resp, err := client.Do(req.WithContext(ctx))
	if !timer.Stop() {
		cancel(errHTTPIdle)
	}
	if errors.Is(context.Cause(ctx), errHTTPIdle) {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, errHTTPIdle
	}
	if err != nil {
		cancel(err)
		return nil, err
	}
	resp.Body = &idleBody{ReadCloser: resp.Body, ctx: ctx, cancel: cancel, timer: timer, interval: interval}
	return resp, nil
}

func (b *idleBody) Read(p []byte) (int, error) {
	if err := context.Cause(b.ctx); err != nil {
		return 0, err
	}
	b.timer.Reset(b.interval)
	n, err := b.ReadCloser.Read(p)
	if !b.timer.Stop() {
		b.cancel(errHTTPIdle)
	}
	if errors.Is(context.Cause(b.ctx), errHTTPIdle) {
		return n, errHTTPIdle
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.cancel(nil)
	return b.ReadCloser.Close()
}
