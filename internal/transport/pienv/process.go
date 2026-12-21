package pienv

import (
	"context"
	"slices"
)

// ProcessOptions runs Argv directly in CWD. Callbacks receive unmodified bytes
// and must return promptly. Set InheritEnv to false for an isolated environment.
type ProcessOptions struct {
	CWD        string
	Argv       []string
	Env        map[string]string
	InheritEnv *bool
	OnStdout   func([]byte)
	OnStderr   func([]byte)
}

// Process uses separate pipes for stdin, stdout and stderr. The opening
// context owns the program. Closing the connection also stops the program.
type Process struct {
	PID int
	programSession
}

func (r *Remote) OpenProcess(ctx context.Context, o ProcessOptions) (*Process, error) {
	c, err := r.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return c.OpenProcess(ctx, o)
}

func (c *Connection) OpenProcess(ctx context.Context, o ProcessOptions) (*Process, error) {
	if !slices.Contains(c.Hello.Features, "process") {
		return nil, &Error{Code: "not_supported", Message: "daemon does not support processes"}
	}
	params := object{"cwd": o.CWD, "argv": o.Argv}
	if o.Env != nil {
		params["env"] = o.Env
	}
	if o.InheritEnv != nil {
		params["inheritEnv"] = *o.InheritEnv
	}
	p := new(Process)
	err := p.start(ctx, c, "process", params, func(e programEvent, data []byte) {
		switch e.Kind {
		case "started":
			p.PID = e.PID
		case "output":
			callback := o.OnStdout
			if e.Stream == "stderr" {
				callback = o.OnStderr
			}
			if callback != nil {
				callback(data)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// WriteInput queues bytes in order, splitting large writes into 1 MiB frames.
func (p *Process) WriteInput(ctx context.Context, data []byte) (int, error) {
	return p.writeInput(ctx, "processWrite", data)
}

// CloseStdin delivers EOF after previously queued input.
func (p *Process) CloseStdin(ctx context.Context) error {
	p.writes.Lock()
	defer p.writes.Unlock()
	return p.control(ctx, "processCloseStdin", object{}, nil, nil)
}

// Close cancels the request and terminates the process group.
func (p *Process) Close() error {
	p.stop()
	return nil
}
