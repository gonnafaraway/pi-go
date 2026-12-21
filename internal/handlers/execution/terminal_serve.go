package execution

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/gonnafaraway/pi-go/internal/integration/local/terminal"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

type terminalSet struct {
	mu         sync.Mutex
	active     map[uint32]*activeTerminal
	links      map[uint32]*holderLink
	executable string
}

type activeTerminal struct {
	device  *terminal.Device
	input   chan []byte
	stopped chan struct{}
}

func validSize(cols, rows int) bool {
	return cols >= 1 && cols <= 4096 && rows >= 1 && rows <= 4096
}

// Serialize controls in arrival order. A busy terminal must not stall the
// daemon's protocol reader while another operation waits for cancellation.
func (s *terminalSet) control(q operation, data []byte) (object, error) {
	s.mu.Lock()
	if link := s.links[q.Target]; link != nil {
		s.mu.Unlock()
		return link.control(q, data)
	}
	defer s.mu.Unlock()
	t := s.active[q.Target]
	if t == nil {
		return nil, syscall.EBADF
	}
	return t.control(q, data)
}

func (t *activeTerminal) control(q operation, data []byte) (object, error) {
	switch q.Op {
	case "ptyWrite":
		if len(data) > pienv.InputChunk {
			return nil, syscall.EINVAL
		}
		select {
		case t.input <- data:
			return object{}, nil
		default:
			return nil, &pienv.Error{Code: "EAGAIN", Message: "terminal input queue is full"}
		}
	case "ptyResize":
		if !validSize(q.Cols, q.Rows) {
			return nil, syscall.EINVAL
		}
		return object{}, t.device.SetSize(q.Cols, q.Rows)
	case "ptyForeground":
		return t.device.Foreground(), nil
	default:
		return nil, syscall.EINVAL
	}
}

func (s *terminalSet) run(ctx context.Context, id uint32, q operation, send func(pienv.Frame) error) pienv.Frame {
	fail := func(err error) pienv.Frame {
		raw, _ := json.Marshal(failure(err))
		return pienv.Frame{Type: pienv.Failure, ID: id, JSON: raw}
	}
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	t, err := spawnTerminal(q)
	if err != nil {
		return fail(err)
	}
	device := t.device
	s.mu.Lock()
	s.active[id] = t
	s.mu.Unlock()
	started, _ := json.Marshal(object{"kind": "started", "pid": device.PID})
	err = send(pienv.Frame{Type: pienv.Event, ID: id, JSON: started})
	if err != nil {
		device.Kill()
	}
	exit, waitErr := t.run(ctx, func(data []byte) error {
		return send(pienv.Frame{Type: pienv.Event, ID: id, JSON: []byte(`{"kind":"output"}`), Data: data})
	}, func() {
		s.mu.Lock()
		delete(s.active, id)
		s.mu.Unlock()
	})
	if err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(&pienv.Error{Code: "aborted", Message: ctx.Err().Error()})
	}
	if waitErr != nil {
		return fail(waitErr)
	}
	raw, _ := json.Marshal(object{"exitCode": exit})
	return pienv.Frame{Type: pienv.Result, ID: id, JSON: raw}
}

func spawnTerminal(q operation) (*activeTerminal, error) {
	if !validSize(q.Cols, q.Rows) || !filepath.IsAbs(q.CWD) || q.Argv != nil && (len(q.Argv) == 0 || q.Argv[0] == "") {
		return nil, syscall.EINVAL
	}
	environ, err := q.environment()
	if err != nil {
		return nil, syscall.EINVAL
	}
	device, err := terminal.Start(
		terminal.Options{Argv: q.Argv, Env: q.Env, CWD: q.CWD, Cols: q.Cols, Rows: q.Rows},
		environ,
	)
	if err != nil {
		return nil, &pienv.Error{Code: "spawn_error", Message: err.Error()}
	}
	return &activeTerminal{device: device, input: make(chan []byte, 16), stopped: make(chan struct{})}, nil
}

func (t *activeTerminal) run(ctx context.Context, emit func([]byte) error, remove func()) (int, error) {
	device := t.device
	var ioJobs sync.WaitGroup
	ioJobs.Go(t.writeInput)
	drained := make(chan struct{})
	activity := make(chan struct{}, 1)
	ioJobs.Go(func() {
		defer close(drained)
		t.readOutput(emit, activity)
	})
	killed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		device.Kill()
		close(killed)
	})
	exit, waitErr := device.Wait()
	if !stop() {
		<-killed
	}
	remove()
	close(t.stopped)
	drainTerminal(ctx, drained, activity)
	_ = device.Close()
	ioJobs.Wait()
	return exit, waitErr
}

func (t *activeTerminal) writeInput() {
	for {
		select {
		case <-t.stopped:
			return
		case data := <-t.input:
			if _, err := t.device.Write(data); err != nil {
				return
			}
		}
	}
}

func (t *activeTerminal) readOutput(emit func([]byte) error, activity chan<- struct{}) {
	buffer := make([]byte, 32<<10)
	for {
		n, err := t.device.Read(buffer)
		if n > 0 {
			if emit(buffer[:n]) != nil {
				t.device.Kill()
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
