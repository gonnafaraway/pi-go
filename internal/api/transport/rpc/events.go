package rpc

import "github.com/gonnafaraway/pi-go/internal/api/repository/session"

func (s *server) publishQueue() {
	pending := s.queue.Snapshot()
	s.send(object{"type": "queue_update", "steering": pending.Steering, "followUp": pending.FollowUp})
}

func (s *server) resetEntryOffset() {
	s.publishedEntries = 0
	if log := s.state.Log; log != nil {
		s.publishedEntries = log.EntryCount()
	}
}

// Only the current writer may publish entries. The command reader must
// never walk the log while a background turn is appending to it.
func (s *server) publishEntries() {
	if log := s.state.Log; log != nil {
		s.publishedEntries = log.WalkFrom(s.publishedEntries, func(entry *session.Entry) {
			s.send(object{"type": "entry_appended", "entry": entry})
		})
	}
}

func (s *server) publishChanges(previous State, req request, err error) {
	if previous.Log != s.state.Log {
		s.resetEntryOffset()
	} else {
		s.publishEntries()
	}
	if previous.Thinking != s.state.Thinking {
		s.send(object{"type": "thinking_level_changed", "level": s.state.Thinking})
	}
	if err == nil && req.Type == "set_session_name" && s.state.Log != nil {
		s.send(object{"type": "session_info_changed", "name": s.state.Log.Name})
	}
}
