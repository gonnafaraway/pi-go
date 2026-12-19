package rpc

import "github.com/gonnafaraway/pi-go/internal/api/repository/session"

func (s *server) stats() session.Stats {
	// The turn owns the journal until it releases the server's cancellation slot.
	if s.state.Log != nil && s.cancel == nil {
		return s.state.Log.Stats()
	}
	stats := session.Stats{SessionID: s.state.ID, SessionFile: s.state.Path}
	for _, m := range s.history {
		stats.AddMessage(m)
	}
	return stats
}
