package env

import (
	"context"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Getenv("PI_TEST_KEEP") == "yes" {
		var err error
		switch os.Args[1] {
		case "serve":
			err = ServeDaemon(context.Background(), os.Stdin, os.Stdout, os.Args[3])
		case "hold":
			err = HoldTerminal(os.Args[2], os.Args[3], os.Stdin, os.Stdout)
		default:
			os.Exit(m.Run())
		}
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSharedDialCancellation(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	unblock := make(chan struct{})
	r := newRemote(t.Context(), func(ctx context.Context) (*Connection, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-unblock:
			return nil, io.EOF
		}
	})
	defer func() { _ = r.Close() }()
	done := make(chan error, 1)
	go func() { _, err := r.Connect(t.Context()); done <- err }()
	<-started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Connect(ctx); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	close(unblock)
	if err := <-done; !errors.Is(err, io.EOF) || calls.Load() != 1 {
		t.Error("wrong shared result", err)
	}
}
