package rpc

import (
	"context"
	"fmt"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (s *server) runBash(ctx context.Context, r request, resp object) {
	result, err := s.state.Bash(ctx, r.Command)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil && !r.ExcludeFromContext && s.state.Log != nil {
		text := fmt.Sprintf("User ran bash command:\n%s\nOutput:\n%s", r.Command, result.Output)
		if result.ExitCode != nil {
			text += fmt.Sprintf("\nExit code: %d", *result.ExitCode)
		}
		if result.Cancelled {
			text += "\nCommand cancelled"
		}
		m := agent.Message{Role: "user", Content: agent.Text(text), Timestamp: time.Now().UnixMilli()}
		if err = s.state.Log.Append(m); err == nil {
			s.history = append(s.history, m)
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
	s.send(resp)
	close(s.done)
}
