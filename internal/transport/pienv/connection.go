package pienv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"
	"time"
)

type Hello struct {
	Protocol                                            int
	Version, OS, Arch, Home, DataHome, Tmpdir, CWD, Exe string
	PID                                                 int
	DriveCwds                                           map[string]string
	Features                                            []string
}
type pending struct {
	frames chan Frame
	done   chan struct{}
}
type Connection struct {
	Hello  Hello
	stream io.ReadWriteCloser
	mu     sync.Mutex
	send   sync.Mutex
	next   uint32
	calls  map[uint32]*pending
	done   chan struct{}
	cause  error
}

func Connect(ctx context.Context, stream io.ReadWriteCloser, token string) (*Connection, error) {
	c := &Connection{stream: stream, calls: map[uint32]*pending{}, done: make(chan struct{})}
	ready := make(chan struct{})
	go func() {
		reader := bufio.NewReaderSize(stream, 64<<10)
		for {
			line, err := reader.ReadSlice('\n')
			if err != nil {
				c.stop(err)
				return
			}
			if strings.TrimRight(string(line), "\r\n") == "PI-ENV "+token {
				break
			}
		}
		close(ready)
		for {
			f, err := ReadFrame(reader)
			if err != nil {
				c.stop(err)
				return
			}
			if f.Type == Ping {
				continue
			}
			if f.Type != Result && f.Type != Failure && f.Type != Event || !json.Valid(f.JSON) {
				c.stop(errors.New("invalid pi-env response"))
				return
			}
			c.mu.Lock()
			ch := c.calls[f.ID]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch.frames <- f:
				case <-ch.done:
				case <-c.done:
					return
				}
			}
		}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		c.stop(ctx.Err())
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.cause
	}
	_, err := c.Call(ctx, "hello", map[string]any{"protocol": 1}, nil, &c.Hello, nil)
	if err == nil && c.Hello.Protocol != 1 {
		err = errors.New("unsupported pi-env protocol")
	}
	if err != nil {
		c.stop(err)
		return nil, err
	}
	go c.keepAlive()
	return c, nil
}

func (c *Connection) keepAlive() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if c.write(Frame{Type: Ping}) != nil {
				return
			}
		}
	}
}

func (c *Connection) stop(err error) {
	c.mu.Lock()
	if c.cause != nil {
		c.mu.Unlock()
		return
	}
	c.cause = &Error{Code: "unknown", Lost: true, Message: err.Error()}
	close(c.done)
	c.mu.Unlock()
	_ = c.stream.Close()
}
func (c *Connection) Close() error { c.stop(io.ErrClosedPipe); return nil }
func (c *Connection) write(f Frame) error {
	c.send.Lock()
	defer c.send.Unlock()
	err := WriteFrame(c.stream, f)
	if err != nil {
		c.stop(err)
	}
	return err
}

// Call delivers progress in wire order. A handler must return promptly.
func (c *Connection) Call(
	ctx context.Context,
	op string,
	fields map[string]any,
	data []byte,
	out any,
	event func(Frame),
) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	msg := map[string]any{}
	maps.Copy(msg, fields)
	msg["op"] = op
	raw, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if len(raw)+len(data) > MaxFrame-9 {
		return nil, errors.New("request too large")
	}
	c.mu.Lock()
	if c.cause != nil {
		c.mu.Unlock()
		return nil, c.cause
	}
	c.next++
	for c.next == 0 || c.calls[c.next] != nil {
		c.next++
	}
	id := c.next
	ch := make(chan Frame, 8)
	p := &pending{ch, make(chan struct{})}
	c.calls[id] = p
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.calls, id); close(p.done); c.mu.Unlock() }()
	if err = c.write(Frame{Request, id, raw, data}); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			_ = c.write(Frame{Type: Cancel, ID: id})
			return nil, ctx.Err()
		case <-c.done:
			return nil, c.cause
		case f := <-ch:
			switch f.Type {
			case Failure:
				var failure Error
				if err = json.Unmarshal(f.JSON, &failure); err != nil {
					return nil, err
				}
				return nil, &failure
			case Result:
				if out != nil {
					err = json.Unmarshal(f.JSON, out)
				}
				return f.Data, err
			case Event:
				if event != nil {
					event(f)
				}
			default:
				return nil, fmt.Errorf("unexpected frame %d", f.Type)
			}
		}
	}
}
