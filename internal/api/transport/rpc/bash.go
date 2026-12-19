package rpc

import (
	"context"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (s *server) runBash(ctx context.Context, r request, resp object) {
	result, err := s.state.Bash(ctx, r.Command)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil && !r.ExcludeFromContext && s.state.Log != nil {
		m := agent.Message{
			Role:        "bashExecution",
			Command:     r.Command,
			ShellResult: &result,
			Timestamp:   time.Now().UnixMilli(),
		}
		if err = s.state.Log.Append(m); err == nil {
			s.history = s.state.Log.History()
			s.chat.Switch(s.state.Log, append([]agent.Message(nil), s.history...))
		}
	}
	if err != nil {
		resp["success"] = false
		resp["error"] = err.Error()
	} else {
		resp["data"] = result
	}
	s.cancel()
	s.cancel = nil
	s.shell = false
	s.finishing = false
	s.publishEntries()
	s.send(resp)
	close(s.done)
}
