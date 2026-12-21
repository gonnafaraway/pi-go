package pienv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filewatch"
)

// WatchOptions configures a daemon watcher. The zero value uses the host
// default, a two-second poll interval and a 10,000-directory budget.
type WatchOptions struct {
	Mode           string
	PollInterval   time.Duration
	MaxDirectories int
}

type FileChange struct {
	Kind  string
	Paths []string
	Err   error
}

// Watcher delivers paths, overflow (a full rescan is needed), or a terminal
// failed event. It never blocks the connection reader on a slow consumer.
type Watcher struct {
	changes chan FileChange
	stop    context.CancelFunc
	done    chan struct{}
	mode    atomic.Value
}

func (w *Watcher) Mode() string               { return w.mode.Load().(string) }
func (w *Watcher) Changes() <-chan FileChange { return w.changes }
func (w *Watcher) Stop()                      { w.stop(); <-w.done }

// Watch starts watching absolute daemon paths. A connection loss ends it.
func (c *Connection) Watch(ctx context.Context, targets []WatchTarget, options WatchOptions) (*Watcher, error) {
	return startWatch(ctx, c, nil, targets, options)
}

// Watch reopens the watcher on a replacement daemon after a transport loss.
// Its first change after recovery is overflow, since intervening edits are unknown.
func (r *Remote) Watch(ctx context.Context, targets []WatchTarget, options WatchOptions) (*Watcher, error) {
	conn, err := r.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return startWatch(ctx, conn, r, targets, options)
}

func startWatch(
	ctx context.Context,
	conn *Connection,
	remote *Remote,
	targets []WatchTarget,
	opts WatchOptions,
) (*Watcher, error) {
	if len(targets) == 0 || opts.PollInterval < 0 || opts.MaxDirectories < 0 ||
		opts.Mode != "" && opts.Mode != "native" && opts.Mode != "polling" {
		return nil, errors.New("invalid file watch options or targets")
	}
	targets = slices.Clone(targets)
	for i := range targets {
		targets[i].Exclude.Names = slices.Clone(targets[i].Exclude.Names)
	}
	fields := object{"targets": targets}
	if opts.Mode != "" {
		fields["mode"] = opts.Mode
	}
	if opts.PollInterval > 0 {
		fields["pollIntervalMs"] = max(1, opts.PollInterval.Milliseconds())
	}
	if opts.MaxDirectories > 0 {
		fields["maxDirectories"] = opts.MaxDirectories
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &Watcher{changes: make(chan FileChange, 16), stop: cancel, done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		defer close(w.done)
		defer close(w.changes)
		defer cancel()
		if remote != nil {
			detach := context.AfterFunc(remote.ctx, cancel)
			defer detach()
		}
		w.run(ctx, conn, remote, fields, ready)
	}()
	select {
	case err := <-ready:
		if err != nil {
			w.Stop()
			return nil, err
		}
		return w, nil
	case <-ctx.Done():
		w.Stop()
		// Preserve a more specific opening failure if the worker has exited.
		select {
		case err := <-ready:
			if err != nil {
				return nil, err
			}
		default:
		}
		return nil, ctx.Err()
	}
}

func (w *Watcher) enqueue(change FileChange) {
	select {
	case w.changes <- change:
		return
	default:
	}
	// This goroutine is the only sender. Discard the stale batch on overflow.
	for len(w.changes) > 0 {
		select {
		case <-w.changes:
		default:
		}
	}
	if change.Kind != "failed" {
		change = FileChange{Kind: "overflow"}
	}
	w.changes <- change
}

func (w *Watcher) run(ctx context.Context, conn *Connection, remote *Remote, fields object, ready chan<- error) {
	first := true
	opened := func(mode string) {
		w.mode.Store(mode)
		if first {
			ready <- nil
			first = false
		} else {
			w.enqueue(FileChange{Kind: "overflow"})
		}
	}
	delay := time.Second
	for {
		err := w.listen(ctx, conn, fields, opened)
		if first {
			ready <- err
			return
		}
		if ctx.Err() != nil {
			return
		}
		var failure *Error
		if remote == nil || !errors.As(err, &failure) || !failure.Lost {
			w.enqueue(FileChange{Kind: "failed", Err: err})
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			conn, err = remote.Connect(ctx)
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return
			}
			if !errors.As(err, &failure) || !failure.Lost {
				w.enqueue(FileChange{Kind: "failed", Err: err})
				return
			}
			delay = min(30*time.Second, 2*delay)
		}
		delay = time.Second
	}
}

func (w *Watcher) listen(parent context.Context, conn *Connection, fields object, opened func(string)) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var failure error
	ready := false
	_, err := conn.Call(ctx, "watch", fields, nil, nil, func(frame Frame) {
		if failure != nil {
			return
		}
		var event struct {
			Kind, Mode, Code, Message string
			Paths                     []string
			Overflow                  bool
		}
		if err := json.Unmarshal(frame.JSON, &event); err != nil {
			failure = err
			cancel()
			return
		}
		switch {
		case event.Kind == "ready" && !ready && (event.Mode == "polling" || event.Mode == "native"):
			ready = true
			opened(event.Mode)
		case event.Kind == "change" && ready && (event.Overflow || event.Paths != nil):
			if event.Mode == "polling" {
				w.mode.Store("polling")
			}
			if event.Overflow {
				w.enqueue(FileChange{Kind: "overflow"})
			} else {
				w.enqueue(FileChange{Kind: "paths", Paths: event.Paths})
			}
		case event.Kind == "error":
			failure = &Error{Code: event.Code, Message: event.Message}
			cancel()
		default:
			failure = fmt.Errorf("invalid watch event %q", event.Kind)
			cancel()
		}
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		select {
		case <-conn.done:
			return conn.cause
		default:
			return err
		}
	}
	return errors.New("watch ended without cancellation")
}

type (
	WatchTarget  = filewatch.WatchTarget
	WatchExclude = filewatch.WatchExclude
)
