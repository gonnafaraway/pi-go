package execution

import (
	"errors"
	"net"
	"os"
	"time"
)

type holderListener struct {
	net.Listener
	socket os.FileInfo // Windows pipes have no filesystem entry.
}

func (h *terminalHolder) validFolder(create bool) bool {
	dir, err := scopeFolder(h.scope, create)
	return err == nil && dir == h.path.folder
}

func (h *terminalHolder) serve(ln *holderListener) error {
	defer func() { _ = ln.Close() }()
	check := time.NewTicker(5 * time.Second)
	defer check.Stop()
	failed := make(chan error, 1)
	go h.accept(ln, failed)
	for {
		select {
		case <-h.shutdown:
			return nil
		case err := <-failed:
			h.close()
			h.requestShutdown()
			return err
		case <-check.C:
			if next := h.repair(ln); next != nil {
				_ = ln.Close()
				ln = next
				go h.accept(ln, failed)
			}
		}
	}
}

func (h *terminalHolder) accept(ln net.Listener, failed chan<- error) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				select {
				case failed <- err:
				case <-h.shutdown:
				}
			}
			return
		}
		go h.handle(conn)
	}
}

// A temp cleaner can unlink a live socket without affecting attached readers.
// Serialize repairs with exit metadata and cleanup. Retry transient errors on
// the next tick without interrupting the program or its current connections.
func (h *terminalHolder) repair(ln *holderListener) *holderListener {
	h.files.Lock()
	defer h.files.Unlock()
	h.mu.Lock()
	closing := h.closing
	h.mu.Unlock()
	if closing || !h.validFolder(true) {
		return nil
	}

	var next *holderListener
	if ln.socket != nil {
		info, err := os.Lstat(h.path.address())
		if err != nil || !os.SameFile(info, ln.socket) {
			next, err = h.path.listen()
			if err != nil {
				return nil
			}
		}
	}
	if info, err := os.Lstat(h.path.metadata()); next != nil || err != nil || !info.Mode().IsRegular() {
		_ = h.save()
	}
	return next
}
