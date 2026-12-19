package session

func (l *Log) EntryCount() int { return len(l.entries) }

// WalkFrom visits newly appended entries in journal order and returns the
// next offset for this log. The callback must treat entries as read-only.
func (l *Log) WalkFrom(offset int, visit func(*Entry)) int {
	for i := max(0, offset); i < len(l.entries); i++ {
		visit(&l.entries[i])
	}
	return len(l.entries)
}

// WalkTree visits entries in display order. Depth increases only at a fork.
// The callback must treat entries as read-only and must not modify the log.
func (l *Log) WalkTree(visit func(*Entry, int)) {
	if l.linear() {
		for i := range l.entries {
			visit(&l.entries[i], 0)
		}
		return
	}
	type frame struct {
		nodes []*Node
		depth int
	}
	stack := []frame{{nodes: l.Tree()}}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		if len(current.nodes) == 0 {
			stack = stack[:last]
			continue
		}
		n := current.nodes[0]
		stack[last].nodes = current.nodes[1:]
		visit(&n.Entry, current.depth)
		if len(n.Children) > 0 {
			depth := current.depth
			if len(n.Children) > 1 {
				depth++
			}
			if len(current.nodes) == 1 {
				stack = stack[:last]
			}
			stack = append(stack, frame{n.Children, depth})
		}
	}
}

func (l *Log) linear() bool {
	for i := 1; i < len(l.entries); i++ {
		if parent := l.entries[i].Parent; parent == nil || *parent != l.entries[i-1].ID {
			return false
		}
	}
	return true
}
