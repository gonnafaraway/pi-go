package env

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func watchService(t *testing.T) *Connection {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	server, client := net.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, server, server, "test")
		_ = server.Close()
	}()
	c, err := Connect(ctx, client, "test")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("daemon did not stop")
		}
	})
	return c
}

func watchEvent(t *testing.T, w *Watcher) FileChange {
	t.Helper()
	select {
	case event, ok := <-w.Changes():
		if !ok {
			t.Fatal("unexpected end of watcher")
		}
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for changes")
	}
	return FileChange{}
}

func waitPath(t *testing.T, w *Watcher, path string) {
	t.Helper()
	for range 20 {
		change := watchEvent(t, w)
		if change.Kind != "paths" {
			t.Fatal("unexpected watch status", change)
		}
		if slices.Contains(change.Paths, path) {
			return
		}
	}
	t.Fatal("missing", path)
}

func TestWatchCoverageAndCancellation(t *testing.T) {
	for _, mode := range []string{"native", "polling"} {
		t.Run(mode, func(t *testing.T) {
			c := watchService(t)
			root := t.TempDir()
			for _, dir := range []string{"nested", ".hidden", "ignored"} {
				if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			targets := []WatchTarget{
				{Path: root, Recursive: true, Exclude: WatchExclude{Names: []string{"ignored"}, Hidden: true}},
			}
			watcher, err := c.Watch(
				t.Context(),
				targets,
				WatchOptions{Mode: mode, PollInterval: 25 * time.Millisecond, MaxDirectories: 2},
			)
			if err != nil {
				t.Fatal(err)
			}
			defer watcher.Stop()
			if watcher.Mode() != mode {
				t.Fatal("wrong watch mode", watcher.Mode())
			}
			targets[0].Exclude.Names[0] = "nested"
			for _, dir := range []string{".hidden", "ignored", "nested"} {
				if err := c.WriteFile(
					t.Context(),
					filepath.Join(root, dir, "файл.txt"),
					[]byte("hello"),
					false,
				); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(root, "nested", "файл.txt")
			if change := watchEvent(t, watcher); change.Kind != "paths" || !slices.Equal(change.Paths, []string{file}) {
				t.Fatal(change)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			waitPath(t, watcher, file)
			watcher.Stop()
			watcher.Stop()
			if _, err := c.Call(t.Context(), "lstat", object{"path": root}, nil, nil, nil); err != nil {
				t.Fatal("stopped the connection", err)
			}
		})
	}
}

func TestWatchMissingFileAndSameTimestamp(t *testing.T) {
	c := watchService(t)
	path := filepath.Join(t.TempDir(), "not-created")
	w, err := c.Watch(
		t.Context(),
		[]WatchTarget{{Path: path}},
		WatchOptions{Mode: "polling", PollInterval: 20 * time.Millisecond},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	stamp := time.Now().Truncate(time.Second)
	for _, text := range []string{"abc", "xyz"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		waitPath(t, w, path)
	}
}

func TestWatchDirectoryLimit(t *testing.T) {
	c := watchService(t)
	root := t.TempDir()
	targets := []WatchTarget{{Path: root, Recursive: true}, {Path: root, Recursive: true}}
	opts := WatchOptions{MaxDirectories: 1, Mode: "polling", PollInterval: 20 * time.Millisecond}
	watcher, err := c.Watch(t.Context(), targets, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()
	if err := os.Mkdir(filepath.Join(root, "extra"), 0o700); err != nil {
		t.Fatal(err)
	}
	event := watchEvent(t, watcher)
	var failure *Error
	if event.Kind != "failed" || !errors.As(event.Err, &failure) || failure.Code != "invalid" {
		t.Fatal(event)
	}
	if _, ok := <-watcher.Changes(); ok {
		t.Fatal("changes followed terminal failure")
	}
	if _, err := c.Watch(t.Context(), targets, opts); !errors.As(err, &failure) || failure.Code != "EINVAL" {
		t.Fatal("startup budget ignored", err)
	}
}

func TestWatchBackpressureAndUTF16(t *testing.T) {
	w := Watcher{changes: make(chan FileChange, 2)}
	for range 3 {
		w.enqueue(FileChange{Kind: "paths", Paths: []string{"a"}})
	}
	if (<-w.Changes()).Kind != "overflow" {
		t.Fatal("silently dropped changes")
	}
	paths := changedPaths(watchSnapshot{}, watchSnapshot{}, map[string]bool{"\ue000": true, "🌍": true, "a": true})
	if !slices.Equal(paths, []string{"a", "🌍", "\ue000"}) {
		t.Fatal(paths)
	}
}
