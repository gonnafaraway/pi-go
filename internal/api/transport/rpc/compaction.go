package rpc

import (
	"context"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Keep the command scanner responsive to abort and get_state during a model
// request. Publish the end event and response together once the server is idle.
func (s *server) runCompaction(ctx context.Context, r request, resp object) {
	var end agent.Event
	result, err := s.chat.CompactWithEvents(ctx, r.CustomInstructions, func(e agent.Event) {
		if e.Type == "compaction_end" {
			end = e
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.send(e.Wire())
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		resp["success"] = false
		resp["error"] = err.Error()
	} else {
		s.history = s.chat.History()
		s.usage = s.chat.ContextUsage()
		resp["data"] = result
	}
	s.cancel()
	s.cancel = nil
	s.compacting = false
	s.manualCompact = false
	s.finishing = false
	s.publishEntries()
	s.send(end.Wire())
	s.send(resp)
	close(s.done)
}
