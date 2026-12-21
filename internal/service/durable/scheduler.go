package durable

import "time"

func (h *Harness) replayableTool(s *checkpoint) bool {
	if s.Phase != "tool" || len(s.Pending) == 0 {
		return false
	}
	name := s.Pending[0].Name
	return len(s.ToolState) > 0 && h.options.RecoverTools[name] != nil ||
		h.options.ReplaySafe != nil && h.options.ReplaySafe(name)
}

// park runs with h.mu held, immediately before the current worker leaves.
// Signal-only reservations need no goroutine and no timer. A timer callback
// verifies its identity because the same conversation may already be asleep
// at a later step when the callback gets the lock.
func (h *Harness) park(s *checkpoint) {
	id := s.ID
	var timer *time.Timer
	if s.Sleep.Until != 0 {
		timer = time.AfterFunc(time.Until(time.UnixMilli(s.Sleep.Until)), func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.parked[id] != timer {
				return
			}
			delete(h.parked, id)
			current, err := h.read(id)
			if err != nil {
				h.fail(err)
				return
			}
			h.start(current)
		})
	}
	h.parked[id] = timer
}

func (h *Harness) stopTimers() {
	for _, timer := range h.parked {
		if timer != nil {
			timer.Stop()
		}
	}
	clear(h.parked)
}
