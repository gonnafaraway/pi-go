package env

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type processPipe struct {
	io.ReadCloser
	io.WriteCloser
	cmd    *exec.Cmd
	closed chan struct{}
}

func (p *processPipe) Close() error {
	defer close(p.closed)
	_ = p.WriteCloser.Close()
	_ = p.ReadCloser.Close()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		_ = p.cmd.Process.Kill()
		return <-done
	}
}

// Retain a bounded diagnostic for failed handshakes. Daemons may keep
// writing stderr after startup, so the writer must always drain it.
type startupLog struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *startupLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := min(4096-l.buf.Len(), len(p))
	_, _ = l.buf.Write(p[:n])
	return len(p), nil
}

func (l *startupLog) message() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, l.buf.String()))
}

// Start invokes a trusted executable with the supplied prefix arguments followed
// by serve --token TOKEN. The context owns the daemon's lifetime.
func Start(ctx context.Context, executable string, prefix ...string) (*Connection, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(nonce[:])
	args := append(append([]string{}, prefix...), "serve", "--token", token)
	cmd := exec.CommandContext(ctx, executable, args...)
	var detail startupLog
	cmd.Stderr = &detail
	cmd.WaitDelay = 2 * time.Second
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errors.Join(err, input.Close())
	}
	if err = cmd.Start(); err != nil {
		return nil, errors.Join(err, input.Close(), output.Close())
	}
	startup, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	pipe := &processPipe{output, input, cmd, make(chan struct{})}
	conn, err := Connect(startup, pipe, token)
	if err != nil {
		<-pipe.closed
		if msg := detail.message(); msg != "" {
			return nil, fmt.Errorf("start pi-env: %w (%s)", err, strings.ReplaceAll(msg, token, "[redacted]"))
		}
	}
	return conn, err
}
