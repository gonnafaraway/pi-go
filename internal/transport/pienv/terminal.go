package pienv

import (
	"context"
	"slices"
	"time"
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
	Keep       *TerminalKeep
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
	PID      int
	Kept     string
	Attached *TerminalAttached
	scope    string
	programSession
}

// OpenTerminal returns after the daemon reports the PID. The context owns
// the attachment. A kept program continues after cancellation.
func (c *Connection) OpenTerminal(ctx context.Context, o TerminalOptions) (*Terminal, error) {
	if c.Hello.OS == "windows" && !slices.Contains(c.Hello.Features, "pty") {
		return nil, &Error{Code: "not_supported", Message: "daemon does not support Windows terminals"}
	}
	params := object{"cwd": o.CWD, "cols": o.Cols, "rows": o.Rows}
	var scope string
	if o.Keep != nil {
		if err := c.requireKept(); err != nil {
			return nil, err
		}
		scope = o.Keep.Scope
		params["keep"] = o.Keep
	}
	if o.Argv != nil {
		params["argv"] = o.Argv
	}
	if o.Env != nil {
		params["env"] = o.Env
	}
	if o.InheritEnv != nil {
		params["inheritEnv"] = *o.InheritEnv
	}
	return c.startAttachment(ctx, "pty", scope, params, o.OnData)
}

func (c *Connection) startAttachment(
	ctx context.Context, op, scope string, params object, onData func([]byte, int64),
) (*Terminal, error) {
	t := &Terminal{scope: scope}
	var offset int64
	err := t.start(ctx, c, op, params, func(e programEvent, data []byte) {
		switch e.Kind {
		case "started", "attached":
			t.PID, t.Kept = e.PID, e.Kept
			if e.Kind == "attached" {
				t.Kept, _ = params["id"].(string)
				t.Attached = &e.TerminalAttached
				offset = e.From
			}
		case "output":
			if e.Offset != nil {
				offset = *e.Offset
			}
			if onData != nil {
				onData(data, offset)
			}
			offset += int64(len(data))
		}
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *Remote) OpenTerminal(ctx context.Context, o TerminalOptions) (*Terminal, error) {
	c, err := r.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return c.OpenTerminal(ctx, o)
}

// Detach leaves a kept terminal running and cancels an ordinary one.
func (t *Terminal) Detach() { t.stop() }

// Close terminates the program and discards any kept output. Use Detach to reconnect later.
func (t *Terminal) Close() error {
	if t.Kept == "" {
		t.Detach()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return t.conn.CloseTerminal(ctx, t.scope, t.Kept)
}

// WriteInput sends raw bytes in chunks of at most 1 MiB.
func (t *Terminal) WriteInput(ctx context.Context, data []byte) (int, error) {
	return t.writeInput(ctx, "ptyWrite", data)
}

func (t *Terminal) Resize(ctx context.Context, cols, rows int) error {
	return t.control(ctx, "ptyResize", object{"cols": cols, "rows": rows}, nil, nil)
}

func (t *Terminal) Foreground(ctx context.Context) (TerminalForeground, error) {
	var job TerminalForeground
	err := t.control(ctx, "ptyForeground", object{}, nil, &job)
	return job, err
}
