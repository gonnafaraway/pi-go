package env

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFileService(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	server, client := net.Pipe()
	done := make(chan error, 1)
	go func() {
		_, _ = fmt.Fprintln(server, "login banner")
		done <- Serve(ctx, server, server, "test")
		_ = server.Close()
	}()
	c, err := Connect(ctx, client, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	path := filepath.Join(t.TempDir(), "проект", "demo.bin")
	want := bytes.Repeat([]byte{0, 255, 42}, chunkSize/3+9)
	if err = c.WriteFile(ctx, path, want, false); err != nil {
		t.Fatal(err)
	}
	data, err := c.ReadFile(ctx, path, int64(len(want)))
	if err != nil || !bytes.Equal(data, want) {
		t.Fatal(len(data), err)
	}
	if _, err = c.ReadFile(ctx, path, 10); err == nil {
		t.Fatal("read limit ignored")
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			var st struct{ Size int }
			if _, err := c.Call(ctx, "lstat", object{"path": path}, nil, &st, nil); err != nil || st.Size != len(want) {
				t.Error(st, err)
			}
		})
	}
	wg.Wait()
	_, err = c.Call(ctx, "lstat", object{"path": path + ".missing"}, nil, nil, nil)
	var remote *Error
	if !errors.As(err, &remote) || remote.Code != "ENOENT" {
		t.Fatal(err)
	}
	_ = c.Close()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestInvalidFrames(t *testing.T) {
	for _, data := range [][]byte{{0, 0, 0, 8}, {1, 0, 0, 1}, {0, 0, 0, 9, 1, 0, 0, 0, 1, 0, 0, 0, 1}} {
		if _, err := ReadFrame(bytes.NewReader(data)); err == nil {
			t.Fatal(data)
		}
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server, client := net.Pipe()
	defer func() { _ = server.Close() }()
	run, abort := context.WithCancel(ctx)
	defer abort()
	result := make(chan Frame, 1)
	go func() {
		_, _ = fmt.Fprintln(server, "PI-ENV demo")
		hello, _ := ReadFrame(server)
		_ = WriteFrame(server, Frame{ID: hello.ID, Type: Result, JSON: []byte(`{"protocol":1}`)})
		req, _ := ReadFrame(server)
		_ = WriteFrame(server, Frame{ID: req.ID, Type: Event, Data: []byte("started")})
		f, _ := ReadFrame(server)
		result <- f
	}()
	c, err := Connect(ctx, client, "demo")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, err = c.Call(run, "exec", nil, nil, nil, func(f Frame) {
		if string(f.Data) == "started" {
			abort()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if f := <-result; f.Type != Cancel || f.ID != 2 {
		t.Fatal(f)
	}
}
