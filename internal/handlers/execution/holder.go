package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

const replayCapacity = 4 << 20

// Terminal output is indexed by absolute byte offset. A slow reader can miss
// bytes but never applies backpressure to the program or to other readers.
type replayBuffer struct {
	data []byte
	end  int64
}

func (r *replayBuffer) append(data []byte) {
	r.end += int64(len(data))
	if len(data) >= replayCapacity {
		data = data[len(data)-replayCapacity:]
		if len(r.data) < replayCapacity {
			r.data = make([]byte, replayCapacity)
		}
	}
	pos := int((r.end - int64(len(data))) % replayCapacity)
	if len(r.data) < replayCapacity {
		n := min(len(data), replayCapacity-len(r.data))
		r.data = append(r.data, data[:n]...)
		pos = (pos + n) % replayCapacity
		data = data[n:]
	}
	n := copy(r.data[pos:], data)
	copy(r.data, data[n:])
}

func (r *replayBuffer) start(from int64) int64 {
	return min(r.end, max(from, r.end-int64(len(r.data))))
}

func (r *replayBuffer) read(dst []byte, from int64) (int64, int) {
	at := r.start(from)
	dst = dst[:min(int64(len(dst)), r.end-at)]
	n := copy(dst, r.data[at%replayCapacity:])
	return at, n + copy(dst[n:], r.data)
}

type terminalHolder struct {
	path      holderPath
	scope     string
	stop      context.CancelFunc
	finished  chan struct{}
	shutdown  chan struct{}
	closeOnce sync.Once

	files    sync.Mutex
	mu       sync.Mutex
	terminal *activeTerminal
	info     pienv.KeptTerminal
	output   replayBuffer
	changed  chan struct{}
	closing  bool
	readers  sync.WaitGroup
}

func (h *terminalHolder) signal() {
	close(h.changed)
	h.changed = make(chan struct{})
}

func (h *terminalHolder) record(data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.output.append(data)
	h.info.End = h.output.end
	h.signal()
	return nil
}

func (h *terminalHolder) run(ctx context.Context, t *activeTerminal) {
	exit, err := t.run(ctx, h.record, func() {
		h.mu.Lock()
		h.terminal = nil
		h.mu.Unlock()
	})
	if err != nil {
		exit = 1
	}
	h.mu.Lock()
	h.info.ExitCode = &exit
	h.signal()
	h.mu.Unlock()
	h.files.Lock()
	if h.validFolder(false) {
		_ = h.save()
	}
	h.files.Unlock()
	close(h.finished)
	timer := time.NewTimer(24 * time.Hour)
	defer timer.Stop()
	select {
	case <-timer.C:
		h.close()
		h.requestShutdown()
	case <-h.shutdown:
	}
}

func (h *terminalHolder) snapshot() pienv.KeptTerminal {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.info
}

func (h *terminalHolder) save() error {
	info := h.snapshot()
	var end *int64
	if info.ExitCode != nil {
		end = &info.End
	}
	data, err := json.Marshal(object{
		"holder": os.Getpid(), "pid": info.PID, "scope": h.scope, "tag": info.Tag, "cols": info.Cols,
		"rows": info.Rows, "startedAt": info.StartedAt, "end": end, "exitCode": info.ExitCode,
	})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(h.path.folder, ".metadata-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), h.path.metadata())
}

func (h *terminalHolder) requestShutdown() {
	h.closeOnce.Do(func() { close(h.shutdown) })
}

func (h *terminalHolder) close() {
	h.mu.Lock()
	h.closing = true
	h.mu.Unlock()
	h.stop()
	<-h.finished
	drained := make(chan struct{})
	go func() { h.readers.Wait(); close(drained) }()
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
	}
	h.files.Lock()
	if h.validFolder(false) {
		h.path.remove()
	}
	h.files.Unlock()
}

// HoldTerminal is the private pi-env hold entry point. The daemon supplies
// the original request on stdin and reads one JSON startup report on stdout.
func HoldTerminal(folder, id string, in io.Reader, out io.WriteCloser) error {
	raw, err := io.ReadAll(io.LimitReader(in, pienv.MaxFrame))
	var q operation
	if err == nil {
		err = json.Unmarshal(raw, &q)
	}
	var h *terminalHolder
	var ln *holderListener
	if err == nil {
		h, ln, err = openHolder(folder, id, q)
	}
	if err != nil {
		_ = json.NewEncoder(out).Encode(holderReport{Error: failure(err)})
		_ = out.Close()
		return err
	}
	err = json.NewEncoder(out).Encode(holderReport{PID: h.snapshot().PID})
	_ = out.Close()
	if err != nil {
		_ = ln.Close()
		h.close()
		return err
	}
	return h.serve(ln)
}

func openHolder(folder, id string, q operation) (*terminalHolder, *holderListener, error) {
	var keep struct {
		Scope *string
		Tag   json.RawMessage
	}
	if !validTerminalID(id) || json.Unmarshal(q.Keep, &keep) != nil || keep.Scope == nil {
		return nil, nil, syscall.EINVAL
	}
	checked, err := scopeFolder(*keep.Scope, true)
	if err != nil {
		return nil, nil, err
	}
	if folder != checked {
		return nil, nil, os.ErrPermission
	}
	p := holderPath{folder, id}
	ln, err := p.listen()
	if err != nil {
		return nil, nil, err
	}
	t, err := spawnTerminal(q)
	if err != nil {
		_ = ln.Close()
		p.removeAddress()
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &terminalHolder{
		path:     p,
		scope:    *keep.Scope,
		terminal: t,
		stop:     cancel,
		info: pienv.KeptTerminal{
			ID:        id,
			PID:       t.device.PID,
			Tag:       keep.Tag,
			Cols:      q.Cols,
			Rows:      q.Rows,
			StartedAt: time.Now().UnixMilli(),
		},
		finished: make(chan struct{}),
		shutdown: make(chan struct{}),
		changed:  make(chan struct{}),
	}
	if err := h.save(); err != nil {
		cancel()
		_, _ = t.run(ctx, h.record, func() {})
		_ = ln.Close()
		p.removeAddress()
		return nil, nil, err
	}
	go h.run(ctx, t)
	return h, ln, nil
}
