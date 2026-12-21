package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/gonnafaraway/pi-go/internal/processgroup"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

const (
	processChunk    = 32 << 10
	outputQueueSize = (4 << 20) / processChunk
	outputGrace     = 100 * time.Millisecond
)

// Own all pipe ends explicitly. Cmd.Wait must be able to reap a wrapper
// before descendants have closed their copies of stdout and stderr.
type processPipes struct {
	stdin, stdout, stderr *os.File
	stop                  func()
}

func startProcess(cmd *exec.Cmd) (*processPipes, error) {
	reader, stdin, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	stdout, out, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	defer func() { _ = out.Close() }()
	stderr, diag, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	defer func() { _ = diag.Close() }()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = reader, out, diag
	cleanup, err := processgroup.Start(cmd)
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, err
	}
	return &processPipes{stdin: stdin, stdout: stdout, stderr: stderr, stop: sync.OnceFunc(cleanup)}, nil
}

func (s *processSet) run(ctx context.Context, id uint32, q operation, send func(pienv.Frame) error) pienv.Frame {
	result, err := s.start(ctx, id, q, send)
	return resultFrame(id, result, err)
}

func (s *processSet) start(ctx context.Context, id uint32, q operation, send func(pienv.Frame) error) (object, error) {
	if len(q.Argv) == 0 || q.Argv[0] == "" || !filepath.IsAbs(q.CWD) {
		return nil, syscall.EINVAL
	}
	environ, err := q.environment()
	if err != nil {
		return nil, &pienv.Error{Code: "EINVAL", Message: err.Error()}
	}
	if ctx.Err() != nil {
		return nil, &pienv.Error{Code: "aborted", Message: "process aborted"}
	}
	cmd := exec.Command(q.Argv[0], q.Argv[1:]...)
	cmd.Dir, cmd.Env = q.CWD, environ
	pipes, err := startProcess(cmd)
	if err != nil {
		return nil, &pienv.Error{Code: "spawn_error", Message: err.Error()}
	}
	defer func() {
		_ = pipes.stdout.Close()
		_ = pipes.stderr.Close()
	}()
	in := &processInput{ready: make(chan struct{}, 1)}
	s.mu.Lock()
	s.inputs[id] = in
	s.mu.Unlock()
	go s.writeInput(id, in, pipes.stdin)
	stop := context.AfterFunc(ctx, pipes.stop)
	defer stop()
	started, _ := json.Marshal(object{"kind": "started", "pid": cmd.Process.Pid})
	err = send(pienv.Frame{Type: pienv.Event, ID: id, JSON: started})
	if err != nil {
		pipes.stop()
	}
	done := make(chan error, 1)
	go func() {
		waitErr := cmd.Wait()
		pipes.stop()
		s.remove(id, in)
		// Interrupt a blocked write even if a detached descendant kept stdin.
		_ = pipes.stdin.Close()
		done <- waitErr
	}()
	if err == nil {
		err = pipes.drain(id, send, done)
	} else {
		<-done
	}
	if ctx.Err() != nil && !errors.Is(context.Cause(ctx), errKill) {
		return nil, &pienv.Error{Code: "aborted", Message: "process aborted"}
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return nil, err
	}
	status := cmd.ProcessState
	code := status.ExitCode()
	if raw, ok := status.Sys().(syscall.WaitStatus); ok && raw.Signaled() {
		code = 128 + int(raw.Signal())
	}
	return object{"exitCode": code}, nil
}

func readProcessStream(id uint32, stream string, src *os.File, frames chan<- pienv.Frame, stop <-chan struct{}) {
	header, _ := json.Marshal(object{"kind": "output", "stream": stream})
	buf := make([]byte, processChunk)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			select {
			case frames <- pienv.Frame{Type: pienv.Event, ID: id, JSON: header, Data: bytes.Clone(buf[:n])}:
			case <-stop:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *processPipes) drain(id uint32, send func(pienv.Frame) error, done <-chan error) error {
	frames := make(chan pienv.Frame, outputQueueSize)
	stop := make(chan struct{})
	defer close(stop)
	var readers sync.WaitGroup
	readers.Go(func() { readProcessStream(id, "stdout", p.stdout, frames, stop) })
	readers.Go(func() { readProcessStream(id, "stderr", p.stderr, frames, stop) })
	go func() { readers.Wait(); close(frames) }()

	var waitErr error
	var idle <-chan time.Time
	for {
		select {
		case waitErr = <-done:
			done = nil
			idle = time.After(outputGrace)
		case f, ok := <-frames:
			if !ok {
				if done != nil {
					return <-done
				}
				return waitErr
			}
			if err := send(f); err != nil {
				p.stop()
				if done != nil {
					<-done
				}
				return err
			}
			if done == nil {
				idle = time.After(outputGrace)
			}
		case <-idle:
			if len(frames) == 0 {
				return waitErr
			}
			idle = time.After(outputGrace)
		}
	}
}
