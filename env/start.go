package env

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os/exec"
	"time"
)

type processPipe struct {
	io.ReadCloser
	io.WriteCloser
	cmd *exec.Cmd
}

func (p *processPipe) Close() error {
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
	return Connect(startup, &processPipe{output, input, cmd}, token)
}
