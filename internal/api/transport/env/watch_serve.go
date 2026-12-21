package env

import (
	"context"
	"encoding/json"
	"errors"
	"hash/maphash"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

type daemonWatch struct {
	watchScanner
	native    *fsnotify.Watcher
	installed map[string]bool
	interval  time.Duration
}

func (w *daemonWatch) close() {
	if w.native != nil {
		_ = w.native.Close()
		w.native = nil
	}
}

func (w *daemonWatch) mode() string {
	if w.polling {
		return "polling"
	}
	return "native"
}

func newDaemonWatch(q operation) (*daemonWatch, error) {
	if q.Targets == nil || q.PollIntervalMS < 0 || q.PollIntervalMS > int64((1<<63-1)/time.Millisecond) ||
		q.Mode != "" && q.Mode != "native" && q.Mode != "polling" {
		return nil, syscall.EINVAL
	}
	for i, t := range q.Targets {
		if !filepath.IsAbs(t.Path) {
			return nil, syscall.EINVAL
		}
		q.Targets[i].Path = filepath.Clean(t.Path)
	}
	w := &daemonWatch{
		watchScanner: watchScanner{targets: q.Targets, maxDirs: 10000, seed: maphash.MakeSeed()},
		installed:    make(map[string]bool), interval: 2 * time.Second,
	}
	if q.MaxDirectories != nil {
		if *q.MaxDirectories < 0 {
			return nil, syscall.EINVAL
		}
		w.maxDirs = *q.MaxDirectories
	}
	if q.PollIntervalMS > 0 {
		w.interval = time.Duration(q.PollIntervalMS) * time.Millisecond
	}
	w.polling = q.Mode == "polling" || q.Mode == "" && watchByPolling(q.Targets)
	if !w.polling {
		watch, err := fsnotify.NewWatcher()
		if err != nil {
			w.polling = true
		} else {
			w.native = watch
		}
	}
	return w, nil
}

// Re-scan after installing directory watches. A creation that raced the first
// scan must be visible either in the next snapshot or in the native queue.
func (w *daemonWatch) sync(ctx context.Context) (watchSnapshot, error) {
	for attempt := 0; ; attempt++ {
		state, err := w.scan(ctx)
		if err != nil || w.native == nil {
			return state, err
		}
		for dir := range w.installed {
			if !state.dirs[dir] {
				_ = w.native.Remove(dir)
				delete(w.installed, dir)
			}
		}
		added := false
		for dir := range state.dirs {
			if w.installed[dir] {
				continue
			}
			if attempt >= 8 || w.native.Add(dir) != nil {
				w.close()
				w.polling = true
				return w.scan(ctx)
			}
			w.installed[dir] = true
			added = true
		}
		if !added {
			return state, nil
		}
	}
}

func watchFrame(ctx context.Context, id uint32, q operation, send func(Frame) error) Frame {
	failed := func(err error) Frame {
		raw, _ := json.Marshal(failure(err))
		return Frame{Type: Failure, ID: id, JSON: raw}
	}
	w, err := newDaemonWatch(q)
	if err != nil {
		return failed(err)
	}
	defer w.close()
	state, err := w.sync(ctx)
	if err != nil {
		return failed(err)
	}
	emit := func(body object) error {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if len(raw) > MaxFrame-9 {
			raw = []byte(`{"kind":"change","overflow":true}`)
		}
		return send(Frame{Type: Event, ID: id, JSON: raw})
	}
	if err := emit(object{"kind": "ready", "mode": w.mode()}); err != nil {
		return failed(err)
	}
	if err := w.run(ctx, state, emit); err != nil && ctx.Err() == nil {
		code := "invalid"
		if errors.Is(err, os.ErrPermission) {
			code = "permission_denied"
		}
		if err := emit(object{"kind": "error", "code": code, "message": err.Error()}); err != nil {
			return failed(err)
		}
	}
	return Frame{Type: Result, ID: id, JSON: []byte("{}")}
}

func (w *daemonWatch) run(ctx context.Context, state watchSnapshot, emit func(object) error) error {
	// Use periodic scans only as a safety net in native mode.
	interval := w.interval
	if w.native != nil {
		interval = max(2*time.Second, interval)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	pending := make(map[string]bool)
	var flush <-chan time.Time
	for {
		var events <-chan fsnotify.Event
		var failures <-chan error
		if w.native != nil {
			events, failures = w.native.Events, w.native.Errors
		}
		overflow := false
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e, open := <-events:
			if open {
				w.eventPaths(e.Name, pending)
				if e.Has(fsnotify.Rename) || e.Has(fsnotify.Remove) {
					delete(w.installed, e.Name)
				}
				if flush == nil {
					flush = time.After(50 * time.Millisecond)
				}
				continue
			}
			overflow = true
		case <-failures:
			overflow = true
		case <-ticker.C:
		// Native backends can silently detach on directory replacement.
		// Periodic reconciliation also covers changes to a symlink target.
		case <-flush:
		}
		flush = nil
		if overflow {
			w.close()
			w.polling = true
		}
		next, err := w.sync(ctx)
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if overflow || events != nil && w.polling {
			ticker.Reset(w.interval)
			if err := emit(object{"kind": "change", "mode": "polling", "overflow": true}); err != nil {
				return err
			}
		} else if paths := changedPaths(state, next, pending); len(paths) > 0 {
			if err := emit(object{"kind": "change", "paths": paths}); err != nil {
				return err
			}
		}
		state = next
		clear(pending)
	}
}
