package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxEventBytes = 16 << 20

type streamCursor struct {
	received, reopened bool
	id                 string
	retry              *time.Duration
}

func isStream(resp *http.Response) bool {
	kind, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return err == nil && kind == "text/event-stream"
}

// A lost POST response is ambiguous. Only resume the response with GET
// and a server-issued cursor. Never reissue a tool invocation.
func (r *remote) readStream(ctx context.Context, resp *http.Response, call *request, dst any) error {
	var cursor streamCursor
	var failure error
	for attempt := 0; ; attempt++ {
		if resp != nil {
			previous := cursor.id
			matched, err := cursor.consume(ctx, resp.Body, call, dst)
			_ = resp.Body.Close()
			if matched || err != nil {
				return err
			}
			if previous != cursor.id {
				attempt = 0
			}
			failure = io.ErrUnexpectedEOF
		}
		if r.version == statelessVersion || cursor.id == "" || attempt >= 5 {
			return failure
		}
		if err := cursor.wait(ctx, attempt); err != nil {
			return err
		}
		next, err := r.do(ctx, http.MethodGet, nil, http.Header{"Last-Event-Id": {cursor.id}})
		resp = nil
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failure = err
			continue
		}
		if next.StatusCode != http.StatusOK {
			_ = next.Body.Close()
			failure = fmt.Errorf("MCP resume: HTTP %s", next.Status)
			if !retryableStatus(next.StatusCode) {
				return failure
			}
			continue
		}
		if !isStream(next) {
			_ = next.Body.Close()
			return errors.New("MCP resume requires an event stream")
		}
		resp = next
	}
}

func (c *streamCursor) wait(ctx context.Context, attempt int) error {
	delay := min(time.Second<<attempt, 30*time.Second)
	if c.retry != nil {
		delay = *c.retry
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *streamCursor) consume(ctx context.Context, body io.Reader, call *request, dst any) (bool, error) {
	scan := bufio.NewScanner(body)
	scan.Buffer(nil, maxEventBytes)
	var data strings.Builder
	var event string
	for scan.Scan() {
		line := scan.Text()
		if line == "" {
			if data.Len() > 0 && (event == "" || event == "message") {
				var msg response
				if err := json.Unmarshal([]byte(data.String()), &msg); err == nil {
					c.received = true
					if matched, err := call.accept(ctx, msg, dst); matched || err != nil {
						return matched, err
					}
				}
			}
			data.Reset()
			event = ""
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			if !strings.ContainsAny(value, "\x00\r\n") {
				c.id = value
			}
		case "retry":
			if ms, err := strconv.ParseUint(value, 10, 32); err == nil {
				delay := time.Duration(ms) * time.Millisecond
				c.retry = &delay
			}
		case "event":
			event = value
		case "data":
			if data.Len()+len(value)+1 > maxEventBytes {
				return false, errors.New("MCP event exceeds size limit")
			}
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err := scan.Err(); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		var netErr interface{ Timeout() bool }
		if !errors.As(err, &netErr) {
			return false, err
		}
	}
	return false, nil
}
