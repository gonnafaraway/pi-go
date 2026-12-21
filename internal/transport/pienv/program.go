package pienv

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

const InputChunk = 1 << 20

// One request owns a running process or one attachment to a terminal.
// Its controls must always use the same connection, even after a reconnect.
type programSession struct {
	conn   *Connection
	id     uint32
	stop   context.CancelFunc
	done   chan struct{}
	writes sync.Mutex
	exit   int
	err    error
}

type programEvent struct {
	TerminalAttached
	Kept   string
	Kind   string
	PID    int
	Offset *int64
	Stream string
}

func (t *programSession) start(
	ctx context.Context,
	c *Connection,
	op string,
	params object,
	handle func(programEvent, []byte),
) error {
	run, stop := context.WithCancel(ctx)
	t.conn, t.stop, t.done = c, stop, make(chan struct{})
	started := make(chan struct{})
	go func() {
		defer close(t.done)
		defer stop()
		var result struct{ ExitCode int }
		_, t.err = c.Call(run, op, params, nil, &result, func(f Frame) {
			var e programEvent
			if json.Unmarshal(f.JSON, &e) != nil {
				return
			}
			switch e.Kind {
			case "started", "attached":
				if t.id == 0 && e.PID > 0 {
					t.id = f.ID
					handle(e, nil)
					close(started)
				}
			case "output":
				handle(e, f.Data)
			}
		})
		t.exit = result.ExitCode
	}()
	select {
	case <-started:
		return nil
	case <-t.done:
		if t.id != 0 {
			return nil
		}
		if t.err == nil {
			return errors.New("program finished before reporting a PID")
		}
		return t.err
	}
}

// RequestID identifies the running operation on this connection.
func (t *programSession) RequestID() uint32 { return t.id }

// Done closes once the program or attachment has finished delivering events.
func (t *programSession) Done() <-chan struct{} { return t.done }

// Wait may be called repeatedly. A cancelled wait leaves the program running.
func (t *programSession) Wait(ctx context.Context) (int, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-t.done:
		return t.exit, t.err
	}
}

func (t *programSession) control(ctx context.Context, op string, params object, data []byte, out any) error {
	select {
	case <-t.done:
		return io.ErrClosedPipe
	default:
	}
	params["target"] = t.id
	_, err := t.conn.Call(ctx, op, params, data, out, nil)
	return err
}

func (t *programSession) writeInput(ctx context.Context, op string, data []byte) (int, error) {
	t.writes.Lock()
	defer t.writes.Unlock()
	n := 0
	for n < len(data) {
		end := min(len(data), n+InputChunk)
		if err := t.control(ctx, op, object{}, data[n:end], nil); err != nil {
			return n, err
		}
		n = end
	}
	return n, nil
}
