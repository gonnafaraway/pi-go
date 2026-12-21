package pienv

import (
	"context"
	"errors"
	"sync"
)

type attempt struct {
	done chan struct{}
	conn *Connection
	err  error
}

// Remote shares a single connection across callers. A failed operation is
// never replayed. A later operation can start a fresh daemon.
type Remote struct {
	ctx     context.Context
	cancel  context.CancelFunc
	dial    func(context.Context) (*Connection, error)
	mu      sync.Mutex
	current *attempt
}

func newRemote(ctx context.Context, dial func(context.Context) (*Connection, error)) *Remote {
	ctx, cancel := context.WithCancel(ctx)
	return &Remote{ctx: ctx, cancel: cancel, dial: dial}
}

func (r *Remote) start(a *attempt) {
	a.conn, a.err = r.dial(r.ctx)
	close(a.done)
}

func (a *attempt) expired() bool {
	select {
	case <-a.done:
		if a.err != nil {
			return true
		}
		select {
		case <-a.conn.done:
			return true
		default:
		}
	default:
	}
	return false
}

// Connect returns the current daemon. Keep handles and multi-call operations
// on that connection, as handles are local to the daemon process.
func (r *Remote) Connect(ctx context.Context) (*Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	if err := r.ctx.Err(); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if r.current == nil || r.current.expired() {
		r.current = &attempt{done: make(chan struct{})}
		go r.start(r.current)
	}
	a := r.current
	r.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.ctx.Done():
		return nil, r.ctx.Err()
	case <-a.done:
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		return a.conn, a.err
	}
}

func (r *Remote) Close() error {
	r.cancel()
	r.mu.Lock()
	a := r.current
	r.mu.Unlock()
	if a != nil {
		<-a.done
		if a.conn != nil {
			return a.conn.Close()
		}
	}
	return nil
}

// Tools reconnects between invocations, never between the read and write
// phases of the same edit.
func (r *Remote) Tools(ctx context.Context, cwd string, names ...string) (*Tools, error) {
	conn, err := r.Connect(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := conn.Tools(cwd, names...)
	if err != nil {
		return nil, err
	}
	tools.remote = r
	return tools, nil
}

func (t *Tools) active(ctx context.Context) (*Connection, error) {
	if t.remote == nil {
		return t.connection, nil
	}
	conn, err := t.remote.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if conn.Hello.OS != t.connection.Hello.OS {
		return nil, errors.New("remote operating system changed")
	}
	return conn, nil
}

// Launcher validates the target up front and resolves the executable on each connection.
type Launcher interface {
	Prepare() (func(context.Context) (string, []string, error), error)
}

func StartRemote(ctx context.Context, target Launcher) (*Remote, error) {
	launch, err := target.Prepare()
	if err != nil {
		return nil, err
	}
	return newRemote(ctx, func(ctx context.Context) (*Connection, error) {
		exe, args, err := launch(ctx)
		if err != nil {
			return nil, err
		}
		return Start(ctx, exe, args...)
	}), nil
}
