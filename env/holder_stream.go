package env

import (
	"encoding/json"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

func holderReply(id uint32, result any, err error) Frame {
	kind := Result
	if err != nil {
		kind = Failure
		result = failure(err)
	}
	raw, _ := json.Marshal(result)
	return Frame{Type: kind, ID: id, JSON: raw}
}

func (h *terminalHolder) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	if checkPeer(conn, false) != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	first, err := ReadFrame(conn)
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	var req struct {
		Protocol int
		Op       string
		Scope    *string
		From     int64
	}
	var result any
	switch {
	case first.Type != Request || json.Unmarshal(first.JSON, &req) != nil || req.From < 0:
		err = syscall.EINVAL
	case req.Protocol != 1:
		err = &Error{Code: "EPROTO", Message: "incompatible terminal protocol"}
	case req.Scope == nil || *req.Scope != h.scope:
		err = os.ErrNotExist
	case req.Op == "info":
		result = h.snapshot()
	case req.Op == "close":
		h.close()
		defer h.requestShutdown()
		result = object{}
	case req.Op == "attach":
		h.attach(conn, req.From)
		return
	default:
		err = syscall.EINVAL
	}
	_ = WriteFrame(conn, holderReply(first.ID, result, err))
	flushHolder(conn)
}

// Windows named pipes discard unread bytes on disconnect.
func flushHolder(conn net.Conn) {
	if f, ok := conn.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
}

func (h *terminalHolder) attach(conn net.Conn, requested int64) {
	h.mu.Lock()
	if h.closing {
		h.mu.Unlock()
		return
	}
	h.readers.Add(1)
	defer h.readers.Done()
	at := h.output.start(requested)
	started, _ := json.Marshal(object{
		"kind": "attached", "pid": h.info.PID, "cols": h.info.Cols, "rows": h.info.Rows,
		"from": at, "skipped": max(0, at-requested), "end": h.output.end,
	})
	h.mu.Unlock()
	if WriteFrame(conn, Frame{Type: Event, JSON: started}) != nil {
		return
	}
	var mu sync.Mutex
	send := func(f Frame) error {
		mu.Lock()
		defer mu.Unlock()
		return WriteFrame(conn, f)
	}
	disconnected := make(chan struct{})
	go func() {
		defer close(disconnected)
		h.controls(conn, send)
	}()
	buf := make([]byte, 32<<10)
	for {
		h.mu.Lock()
		from, n := h.output.read(buf, at)
		exit, changed := h.info.ExitCode, h.changed
		h.mu.Unlock()
		if n > 0 {
			raw, _ := json.Marshal(object{"kind": "output", "offset": from})
			if send(Frame{Type: Event, JSON: raw, Data: buf[:n]}) != nil {
				return
			}
			at = from + int64(n)
		} else if exit != nil {
			raw, _ := json.Marshal(object{"kind": "ended", "exitCode": *exit, "end": at})
			_ = send(Frame{Type: Event, JSON: raw})
			flushHolder(conn)
			return
		} else {
			select {
			case <-changed:
			case <-disconnected:
				return
			}
		}
	}
}

func (h *terminalHolder) controls(conn net.Conn, send func(Frame) error) {
	for {
		f, err := ReadFrame(conn)
		if err != nil {
			return
		}
		var q operation
		if f.Type != Request || json.Unmarshal(f.JSON, &q) != nil {
			return
		}
		switch q.Op {
		case "write":
			if len(f.Data) > terminalWriteChunk || !h.writeInput(f.Data) {
				return
			}
			continue
		case "resize":
			q.Op = "ptyResize"
		case "foreground":
			q.Op = "ptyForeground"
		default:
			return
		}
		job, err := h.control(q, f.Data)
		if q.Op == "ptyForeground" && send(holderReply(f.ID, job, err)) != nil {
			return
		}
	}
}

// Apply backpressure to this attachment without blocking other clients or
// dropping bytes when a long paste fills the terminal's input queue.
func (h *terminalHolder) writeInput(data []byte) bool {
	h.mu.Lock()
	t := h.terminal
	h.mu.Unlock()
	if t == nil {
		return false
	}
	select {
	case t.input <- data:
		return true
	case <-t.stopped:
		return false
	}
}

func (h *terminalHolder) control(q operation, data []byte) (object, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.terminal == nil {
		return nil, syscall.EBADF
	}
	job, err := h.terminal.control(q, data)
	if err == nil && q.Op == "ptyResize" {
		h.info.Cols, h.info.Rows = q.Cols, q.Rows
	}
	return job, err
}
