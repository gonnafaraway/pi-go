package env

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"
)

// TerminalOptions describes an interactive program on the daemon host. Omitting
// Argv starts the default shell. OnData receives raw terminal bytes in order
// and must return promptly without waiting for another daemon call.
type TerminalOptions struct {
	CWD        string
	Argv       []string
	Env        map[string]string
	InheritEnv *bool
	Cols, Rows int
	OnData     func(data []byte, offset int64)
}

type TerminalForeground struct {
	Kind string
	PID  int
	Name string
}

// Terminal is bound to the connection that started it. It is never replayed
// on a replacement connection.
type Terminal struct {
	PID    int
	conn   *Connection
	id     uint32
	stop   context.CancelFunc
	done   chan struct{}
	writes sync.Mutex
	exit   int
	err    error
}

// OpenTerminal returns after the daemon reports the PID. The context owns
// the lifetime of the program, including after this function returns.
func (c *Connection) OpenTerminal(ctx context.Context, o TerminalOptions) (*Terminal, error) {
	if c.Hello.OS == "windows" && !slices.Contains(c.Hello.Features, "pty") {
		return nil, &Error{Code: "not_supported", Message: "daemon does not support Windows terminals"}
	}
	run, stop := context.WithCancel(ctx)
	t := &Terminal{conn: c, done: make(chan struct{}), stop: stop}
	params := object{"cwd": o.CWD, "cols": o.Cols, "rows": o.Rows}
	if o.Argv != nil {
		params["argv"] = o.Argv
	}
	if o.Env != nil {
		params["env"] = o.Env
	}
	if o.InheritEnv != nil {
		params["inheritEnv"] = *o.InheritEnv
	}
	started := make(chan struct{})
	go t.follow(run, started, params, o.OnData)
	select {
	case <-started:
		return t, nil
	case <-t.done:
		if t.id != 0 {
			return t, nil
		}
		if t.err == nil {
			return nil, errors.New("terminal finished before reporting a PID")
		}
		return nil, t.err
	}
}

func (t *Terminal) follow(ctx context.Context, started chan struct{}, params object, onData func([]byte, int64)) {
	defer close(t.done)
	defer t.stop()
	var result struct{ ExitCode int }
	var offset int64
	_, t.err = t.conn.Call(ctx, "pty", params, nil, &result, func(f Frame) {
		var e struct {
			Kind   string
			PID    int
			Offset *int64
		}
		if json.Unmarshal(f.JSON, &e) != nil {
			return
		}
		switch e.Kind {
		case "started":
			if t.id == 0 && e.PID > 0 {
				t.id, t.PID = f.ID, e.PID
				close(started)
			}
		case "output":
			if e.Offset != nil {
				offset = *e.Offset
			}
			if onData != nil {
				onData(f.Data, offset)
			}
			offset += int64(len(f.Data))
		}
	})
	t.exit = result.ExitCode
}

func (r *Remote) OpenTerminal(ctx context.Context, o TerminalOptions) (*Terminal, error) {
	c, err := r.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return c.OpenTerminal(ctx, o)
}

// Wait may be called repeatedly. A cancelled wait leaves the program running.
func (t *Terminal) Wait(ctx context.Context) (int, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-t.done:
		return t.exit, t.err
	}
}

// Close requests cancellation without waiting for the daemon to reply.
func (t *Terminal) Close() error { t.stop(); return nil }

func (t *Terminal) control(ctx context.Context, op string, params object, data []byte, out any) error {
	select {
	case <-t.done:
		return io.ErrClosedPipe
	default:
	}
	params["target"] = t.id
	_, err := t.conn.Call(ctx, op, params, data, out, nil)
	return err
}

// WriteInput sends raw bytes in chunks of at most 1 MiB.
func (t *Terminal) WriteInput(ctx context.Context, data []byte) (int, error) {
	t.writes.Lock()
	defer t.writes.Unlock()
	n := 0
	for n < len(data) {
		end := min(len(data), n+terminalWriteChunk)
		if err := t.control(ctx, "ptyWrite", object{}, data[n:end], nil); err != nil {
			return n, err
		}
		n = end
	}
	return n, nil
}

func (t *Terminal) Resize(ctx context.Context, cols, rows int) error {
	return t.control(ctx, "ptyResize", object{"cols": cols, "rows": rows}, nil, nil)
}

func (t *Terminal) Foreground(ctx context.Context) (TerminalForeground, error) {
	var job TerminalForeground
	err := t.control(ctx, "ptyForeground", object{}, nil, &job)
	return job, err
}
