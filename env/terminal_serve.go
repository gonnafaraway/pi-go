package env

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const terminalWriteChunk = 1 << 20

type terminalSet struct {
	mu     sync.Mutex
	active map[uint32]*activeTerminal
}

type activeTerminal struct {
	device *nativeTerminal
	input  chan []byte
}

func validSize(cols, rows int) bool {
	return cols >= 1 && cols <= 4096 && rows >= 1 && rows <= 4096
}

// Serialize controls in arrival order. A busy terminal must not stall the
// daemon's protocol reader while another operation waits for cancellation.
func (s *terminalSet) control(q operation, data []byte) (object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.active[q.Target]
	if t == nil {
		return nil, syscall.EBADF
	}
	switch q.Op {
	case "ptyWrite":
		if len(data) > terminalWriteChunk {
			return nil, syscall.EINVAL
		}
		select {
		case t.input <- data:
			return object{}, nil
		default:
			return nil, &Error{Code: "EAGAIN", Message: "terminal input queue is full"}
		}
	case "ptyResize":
		if !validSize(q.Cols, q.Rows) {
			return nil, syscall.EINVAL
		}
		return object{}, t.device.resize(q.Cols, q.Rows)
	case "ptyForeground":
		return t.device.foreground(), nil
	default:
		return nil, syscall.EINVAL
	}
}

func (s *terminalSet) run(ctx context.Context, id uint32, q operation, send func(Frame) error) Frame {
	fail := func(err error) Frame {
		raw, _ := json.Marshal(failure(err))
		return Frame{Type: Failure, ID: id, JSON: raw}
	}
	if !validSize(q.Cols, q.Rows) || !filepath.IsAbs(q.CWD) || q.Argv != nil && (len(q.Argv) == 0 || q.Argv[0] == "") {
		return fail(syscall.EINVAL)
	}
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	environ, err := q.environment()
	if err != nil {
		return fail(syscall.EINVAL)
	}
	device, err := startTerminal(q, environ)
	if err != nil {
		return fail(&Error{Code: "spawn_error", Message: err.Error()})
	}
	t := &activeTerminal{device: device, input: make(chan []byte, 16)}
	s.mu.Lock()
	s.active[id] = t
	s.mu.Unlock()
	started, _ := json.Marshal(object{"kind": "started", "pid": device.pid})
	err = send(Frame{Type: Event, ID: id, JSON: started})
	if err != nil {
		device.kill()
	}
	var ioJobs sync.WaitGroup
	ioJobs.Go(t.writeInput)
	drained := make(chan struct{})
	activity := make(chan struct{}, 1)
	ioJobs.Go(func() {
		defer close(drained)
		t.readOutput(id, send, activity)
	})
	killed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		device.kill()
		close(killed)
	})
	exit, waitErr := device.wait()
	if !stop() {
		<-killed
	}
	s.mu.Lock()
	delete(s.active, id)
	close(t.input)
	s.mu.Unlock()
	drainTerminal(ctx, drained, activity)
	_ = device.Close()
	ioJobs.Wait()
	if err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(&Error{Code: "aborted", Message: ctx.Err().Error()})
	}
	if waitErr != nil {
		return fail(waitErr)
	}
	raw, _ := json.Marshal(object{"exitCode": exit})
	return Frame{Type: Result, ID: id, JSON: raw}
}

func (t *activeTerminal) writeInput() {
	for data := range t.input {
		if _, err := t.device.Write(data); err != nil {
			return
		}
	}
}

func (t *activeTerminal) readOutput(id uint32, send func(Frame) error, activity chan<- struct{}) {
	buffer := make([]byte, 32<<10)
	frame := Frame{Type: Event, ID: id, JSON: []byte(`{"kind":"output"}`)}
	for {
		n, err := t.device.Read(buffer)
		if n > 0 {
			frame.Data = buffer[:n]
			if send(frame) != nil {
				t.device.kill()
				return
			}
			select {
			case activity <- struct{}{}:
			default:
			}
		}
		if err != nil || n == 0 {
			return
		}
	}
}

// Background processes may keep the terminal open after the program exits.
// Match Pi's 100 ms quiet period while allowing final output to drain.
func drainTerminal(ctx context.Context, drained, activity <-chan struct{}) {
	const grace = 100 * time.Millisecond
	timer := time.NewTimer(grace)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-drained:
			return
		case <-timer.C:
			return
		case <-activity:
			timer.Reset(grace)
		}
	}
}
