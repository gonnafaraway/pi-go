package execution

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

type holderReport struct {
	PID   int          `json:"pid,omitempty"`
	Error *pienv.Error `json:"error,omitempty"`
}

func (s *terminalSet) launch(ctx context.Context, folder string, request []byte) (string, error) {
	id := strings.ToLower(rand.Text()[:12])
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	cmd, err := startHolderProcess(func() *exec.Cmd {
		cmd := exec.Command(s.executable, "hold", folder, id)
		// Pass arguments and environment through stdin, never through the process list.
		cmd.Stdin = bytes.NewReader(request)
		cmd.Stdout = w
		return cmd
	})
	_ = w.Close()
	if err != nil {
		return "", err
	}
	go func() { _ = cmd.Wait() }()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(startup, func() { _ = r.Close() })
	defer stop()
	var report holderReport
	if err := json.NewDecoder(r).Decode(&report); err != nil {
		_ = cmd.Process.Kill()
		return "", err
	}
	if report.Error != nil {
		return "", report.Error
	}
	if report.PID <= 0 {
		return "", syscall.EINVAL
	}
	return id, nil
}

func (s *terminalSet) kept(ctx context.Context, f pienv.Frame, q operation, send func(pienv.Frame) error) pienv.Frame {
	result, err := s.keptRequest(ctx, f, q, send)
	return resultFrame(f.ID, result, err)
}

func (s *terminalSet) keptRequest(
	ctx context.Context,
	f pienv.Frame,
	q operation,
	send func(pienv.Frame) error,
) (object, error) {
	if s.executable == "" {
		return nil, syscall.ENOTSUP
	}
	if q.Op == "pty" {
		var keep struct{ Scope *string }
		if json.Unmarshal(q.Keep, &keep) != nil {
			return nil, syscall.EINVAL
		}
		q.Scope = keep.Scope
	}
	if q.Scope == nil || q.From < 0 {
		return nil, syscall.EINVAL
	}
	scope := *q.Scope
	folder, err := scopeFolder(scope, q.Op == "pty")
	if q.Op == "ptyList" && errors.Is(err, os.ErrNotExist) {
		return object{"terminals": []pienv.KeptTerminal{}}, nil
	}
	if err != nil {
		return nil, err
	}
	switch q.Op {
	case "pty":
		q.ID, err = s.launch(ctx, folder, f.JSON)
		if err != nil {
			return nil, err
		}
		q.From = 0
	case "ptyList":
		return listHeld(ctx, folder, scope)
	}
	if !validTerminalID(q.ID) {
		return nil, os.ErrNotExist
	}
	p := holderPath{folder, q.ID}
	if q.Op == "ptyClose" {
		return object{}, p.request(ctx, scope, "close", nil)
	}
	conn, err := p.connect(ctx, scope, "attach", q.From)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	link := &holderLink{conn: conn, front: make(chan pienv.Frame, 1), done: make(chan struct{})}
	defer func() {
		s.mu.Lock()
		delete(s.links, f.ID)
		s.mu.Unlock()
		close(link.done)
	}()
	return s.followKept(ctx, link, f.ID, q, send)
}

func listHeld(ctx context.Context, folder, scope string) (object, error) {
	ids, err := terminalIDs(folder)
	if err != nil {
		return nil, err
	}
	all := make([]pienv.KeptTerminal, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := holderPath{folder, id}
		var info pienv.KeptTerminal
		if err := p.request(ctx, scope, "info", &info); err == nil {
			all = append(all, info)
		}
	}
	slices.SortStableFunc(all, func(a, b pienv.KeptTerminal) int { return cmp.Compare(a.StartedAt, b.StartedAt) })
	return object{"terminals": all}, nil
}

func (p holderPath) connect(ctx context.Context, scope, op string, from int64) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := p.dial(ctx)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		p.remove()
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if err = checkPeer(conn, true); err == nil {
		raw, _ := json.Marshal(object{"protocol": 1, "scope": scope, "op": op, "from": from})
		err = pienv.WriteFrame(conn, pienv.Frame{Type: pienv.Request, JSON: raw})
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (p holderPath) request(ctx context.Context, scope, op string, out any) error {
	conn, err := p.connect(ctx, scope, op, 0)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	f, err := pienv.ReadFrame(conn)
	if err != nil {
		return err
	}
	return decodeHolderReply(f, out)
}

func decodeHolderReply(f pienv.Frame, out any) error {
	if f.Type == pienv.Failure {
		var e pienv.Error
		if err := json.Unmarshal(f.JSON, &e); err != nil {
			return err
		}
		return &e
	}
	if f.Type != pienv.Result {
		return syscall.EINVAL
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(f.JSON, out)
}

type holderLink struct {
	conn  net.Conn
	front chan pienv.Frame
	done  chan struct{}
}

// The daemon's single control reader preserves input order on each attachment.
func (l *holderLink) control(q operation, data []byte) (object, error) {
	var op string
	switch q.Op {
	case "ptyWrite":
		if len(data) > pienv.InputChunk {
			return nil, syscall.EINVAL
		}
		op = "write"
	case "ptyResize":
		if !validSize(q.Cols, q.Rows) {
			return nil, syscall.EINVAL
		}
		op = "resize"
	case "ptyForeground":
		op = "foreground"
	default:
		return nil, syscall.EINVAL
	}
	raw, _ := json.Marshal(object{"op": op, "cols": q.Cols, "rows": q.Rows})
	_ = l.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if err := pienv.WriteFrame(l.conn, pienv.Frame{Type: pienv.Request, ID: 1, JSON: raw, Data: data}); err != nil {
		return nil, syscall.EBADF
	}
	if op != "foreground" {
		return object{}, nil
	}
	select {
	case <-l.done:
		return nil, syscall.EBADF
	case f := <-l.front:
		var job object
		err := decodeHolderReply(f, &job)
		return job, err
	case <-time.After(3 * time.Second):
		_ = l.conn.Close()
		return nil, syscall.EBADF
	}
}

func (s *terminalSet) followKept(
	ctx context.Context,
	l *holderLink,
	id uint32,
	q operation,
	send func(pienv.Frame) error,
) (object, error) {
	var end *int
	for {
		f, err := pienv.ReadFrame(l.conn)
		if ctx.Err() != nil {
			return nil, &pienv.Error{Code: "aborted", Message: ctx.Err().Error()}
		}
		if err != nil {
			if end != nil && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe)) {
				return object{"exitCode": *end}, nil
			}
			return nil, &pienv.Error{Code: "ECONNRESET", Message: "lost kept terminal"}
		}
		if f.Type != pienv.Event {
			if f.ID == 0 {
				return nil, decodeHolderReply(f, nil)
			}
			select {
			case l.front <- f:
			default:
				return nil, syscall.EINVAL
			}
			continue
		}
		var event struct {
			Kind     string
			PID      int
			ExitCode *int
		}
		if err := json.Unmarshal(f.JSON, &event); err != nil {
			return nil, err
		}
		switch event.Kind {
		case "attached":
			s.mu.Lock()
			s.links[id] = l
			s.mu.Unlock()
			if q.Op == "pty" {
				f.JSON, _ = json.Marshal(object{"kind": "started", "pid": event.PID, "kept": q.ID})
			}
		case "ended":
			end = event.ExitCode
			continue
		case "output":
		default:
			return nil, syscall.EINVAL
		}
		f.ID = id
		if err := send(f); err != nil {
			return nil, err
		}
	}
}
