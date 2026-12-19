package rpc

import (
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type sessionStats struct {
	session.Stats
	ContextUsage *chat.ContextUsage `json:"contextUsage,omitempty"`
}

func (s *server) stats() sessionStats {
	// During a turn only read snapshots updated by the event sink under s.mu.
	result := sessionStats{ContextUsage: s.usage}
	if s.cancel == nil {
		result.ContextUsage = s.chat.ContextUsage()
		if s.state.Log != nil {
			result.Stats = s.state.Log.Stats()
			return result
		}
	}
	result.SessionID = s.state.ID
	result.SessionFile = s.state.Path
	for _, m := range s.history {
		result.AddMessage(m)
	}
	return result
}
