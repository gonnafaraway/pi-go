package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

type delayedResponse struct {
	headers time.Duration
	gaps    []time.Duration
}

func (d delayedResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(d.headers):
	}
	return &http.Response{StatusCode: 200, Body: &delayedBody{ctx: req.Context(), gaps: d.gaps}}, nil
}

type delayedBody struct {
	ctx  context.Context
	gaps []time.Duration
}

func (d *delayedBody) Read(p []byte) (int, error) {
	if len(d.gaps) == 0 {
		return 0, io.EOF
	}
	select {
	case <-d.ctx.Done():
		return 0, d.ctx.Err()
	case <-time.After(d.gaps[0]):
		d.gaps = d.gaps[1:]
		return copy(p, "x"), nil
	}
}

func (*delayedBody) Close() error { return nil }

func TestHTTPIdleTimeout(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		idle, headers, deadline time.Duration
		gaps                    []time.Duration
		want                    string
		problem                 error
	}{
		{"headers", time.Minute, 2 * time.Minute, 0, nil, "", errHTTPIdle},
		{"stalled body", time.Minute, 0, 0, []time.Duration{time.Second, 2 * time.Minute}, "x", errHTTPIdle},
		{"long active stream", 5 * time.Minute, 4 * time.Minute, 0, []time.Duration{4 * time.Minute, 4 * time.Minute}, "xx", nil},
		{"disabled", 0, 6 * time.Minute, 0, []time.Duration{6 * time.Minute}, "x", nil},
		{"caller deadline", time.Minute, 2 * time.Minute, time.Second, nil, "", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.deadline > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.deadline)
					defer cancel()
				}
				req, err := http.NewRequestWithContext(ctx, "GET", "https://example.test", nil)
				if err != nil {
					t.Fatal(err)
				}
				c := Client{
					HTTP:            &http.Client{Transport: delayedResponse{tc.headers, tc.gaps}},
					HTTPIdleTimeout: tc.idle,
				}
				res, err := c.do(req)
				var got []byte
				if err == nil {
					time.Sleep(8 * time.Minute) // Time in a UI callback is outside network reads.
					got, err = io.ReadAll(res.Body)
					_ = res.Body.Close()
				}
				if !errors.Is(err, tc.problem) || string(got) != tc.want {
					t.Fatal(string(got), err)
				}
				if tc.deadline != 0 && errors.Is(err, errHTTPIdle) {
					t.Fatal("caller cancellation was reclassified")
				}
			})
		})
	}
}

func TestWebSocketTimeout(t *testing.T) {
	for _, d := range []time.Duration{-1, 0, 300 * time.Millisecond} {
		c := socketClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
		want := 15 * time.Second
		if d >= 0 {
			c.WebSocketConnectTimeout = &d
			want = d
		}
		req, err := c.socketRequest(t.Context(), "https://example.test/ws", []byte(`{"model":"demo","input":[]}`))
		if err != nil || req.dialer.HandshakeTimeout != want {
			t.Fatal(d, req.dialer.HandshakeTimeout, err)
		}
	}
}
