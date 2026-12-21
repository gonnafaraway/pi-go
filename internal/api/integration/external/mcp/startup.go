package mcp

import (
	"context"
	"maps"
	"slices"
	"time"
)

// Workers build isolated listings. Only the session owner publishes them,
// between requests, so in-flight tools always use a consistent transport.
type pendingServer struct {
	cancel context.CancelFunc
	ready  chan struct{}
	set    *Set
	err    error
}

func (s *Session) startConnections() {
	s.pending = make(map[string]*pendingServer)
	s.Set.closePending = func() {
		for _, p := range s.pending {
			p.cancel()
		}
		for name := range s.pending {
			s.discardConnection(name)
		}
	}
	slots := make(chan struct{}, 8)
	for _, name := range slices.Sorted(maps.Keys(s.specs)) {
		c := s.specs[name]
		if c.Enabled != nil && !*c.Enabled {
			continue
		}
		ctx, cancel := context.WithCancel(s.ctx)
		p := &pendingServer{set: newToolSet(s.Set.local), cancel: cancel, ready: make(chan struct{})}
		s.pending[name] = p
		s.failures[name] = "connecting"
		go func() {
			defer close(p.ready)
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				p.err = p.set.add(ctx, name, c)
			case <-ctx.Done():
				p.err = ctx.Err()
			}
		}()
	}
}

func (s *Session) discardConnection(name string) {
	if p := s.pending[name]; p != nil {
		delete(s.pending, name)
		p.cancel()
		<-p.ready
		p.set.Close()
	}
}

func (s *Session) Pending() bool { return len(s.pending) > 0 }

func (s *Session) PollStartup() bool {
	changed := s.scriptPublished
	s.scriptPublished = false
	return s.publishReady() || changed
}

func (s *Session) publishReady() bool {
	if !s.Pending() {
		return false
	}
	changed := false
	for _, name := range slices.Sorted(maps.Keys(s.pending)) {
		p := s.pending[name]
		select {
		case <-p.ready:
		default:
			continue
		}
		delete(s.pending, name)
		if len(p.set.servers) > 0 {
			// A stdio server's process lifetime follows its initialization context.
			p.set.servers[0].cancelStartup = p.cancel
		} else {
			p.cancel()
		}
		if err := s.install(name, s.specs[name], p.set, p.err); err != nil {
			s.Set.mu.Lock()
			s.failures[name] = connectionState(err)
			s.Set.mu.Unlock()
		}
		changed = true
	}
	return changed
}

func directTools(c config) bool {
	return c.Exposure == "direct" ||
		slices.ContainsFunc(c.ToolExposure, func(r rule) bool { return r.exposure == "direct" })
}

// WaitStartup shares one deadline across all direct servers. A slow server
// keeps connecting after the first prompt proceeds.
func (s *Session) WaitStartup(ctx context.Context, wait time.Duration) (changed, timedOut bool) {
	if s.waited || !s.Pending() {
		return s.PollStartup(), false
	}
	s.waited = true
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for name, p := range s.pending {
		if !directTools(s.specs[name]) {
			continue
		}
		select {
		case <-p.ready:
		case <-timer.C:
			return s.PollStartup(), true
		case <-ctx.Done():
			return s.PollStartup(), false
		case <-s.ctx.Done():
			return false, false
		}
	}
	return s.PollStartup(), false
}
