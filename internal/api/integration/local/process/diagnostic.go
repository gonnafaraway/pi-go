// Package process collects bounded diagnostics for subprocess startup.
package process

import (
	"strings"
	"sync"
)

// Retain a bounded diagnostic for failed handshakes. Daemons may keep
// writing stderr after startup, so the writer must always drain it.
type Diagnostic struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *Diagnostic) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := min(4096-l.buf.Len(), len(p))
	_, _ = l.buf.Write(p[:n])
	return len(p), nil
}

func (l *Diagnostic) Message() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, l.buf.String()))
}
