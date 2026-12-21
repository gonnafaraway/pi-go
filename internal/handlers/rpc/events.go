package rpc

import "github.com/gonnafaraway/pi-go/internal/repository/session"

func (s *server) publishQueue() {
	pending := s.queue.Snapshot()
	s.send(object{"type": "queue_update", "steering": pending.Steering, "followUp": pending.FollowUp})
}

func (s *server) resetEntryOffset() {
	s.publishedEntries = 0
	s.journal = session.View{}
	if log := s.state.Log; log != nil {
		s.journal = log.View()
		s.publishedEntries = log.EntryCount()
		s.publishedName = log.Name
	}
}

// Only the current writer may publish entries. The command reader must
// never walk the log while a background turn is appending to it.
func (s *server) publishEntries() {
	if log := s.state.Log; log != nil {
		s.journal = log.View()
		s.publishedEntries = log.WalkFrom(s.publishedEntries, func(entry *session.Entry) {
			// Ordinary messages and session changes have their own events.
			// Pi reserves entry_appended for extension and accounting entries.
			switch entry.Type {
			case "custom", "custom_message", "context_edit", "usage":
				s.send(object{"type": "entry_appended", "entry": entry})
			case "compaction":
				if entry.FromHook {
					s.send(object{"type": "entry_appended", "entry": entry})
				}
			}
			if entry.Type == "session_info" && entry.Name != s.publishedName {
				s.publishedName = entry.Name
				s.send(object{"type": "session_info_changed", "name": entry.Name})
			}
		})
	}
}

func (s *server) publishChanges(previous State) {
	if previous.Log != s.state.Log {
		s.resetEntryOffset()
	} else {
		s.publishEntries()
	}
	if previous.Thinking != s.state.Thinking {
		s.send(object{"type": "thinking_level_changed", "level": s.state.Thinking})
	}
}
