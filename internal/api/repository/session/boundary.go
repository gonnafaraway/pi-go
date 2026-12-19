package session

// UsageBoundary returns the number of projected messages since the latest
// invalidation, or -1 without one. A context edit can hide a retained reply.
func (l *Log) UsageBoundary() (int, bool) {
	id := l.parent
	count := 0
	for i := len(l.entries) - 1; i >= 0 && id != nil; i-- {
		e := &l.entries[i]
		if e.ID != *id {
			continue
		}
		id = e.Parent
		switch e.Type {
		case "compaction":
			return count, true
		case "context_edit":
			return count, false
		case "branch_summary", "custom_message":
			count++
		case "message":
			if m := e.Message; m != nil &&
				(m.Role != "bashExecution" || m.ShellResult != nil && !m.ExcludeFromContext) {
				count++
			}
		}
	}
	return -1, false
}
