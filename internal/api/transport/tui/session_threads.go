package tui

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Parent paths are untrusted metadata. Resolve only against the already
// listed sessions, without opening files or walking the filesystem.
func sessionPathKey(path string) string {
	if path == "" {
		return ""
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

type sessionThread struct {
	choice   *sessionChoice
	children []*sessionThread
	latest   time.Time
	visited  bool
}

func threadRows(choices []*sessionChoice) []treeRow {
	nodes := make([]*sessionThread, 0, len(choices))
	byPath := make(map[string]*sessionThread, len(choices))
	for _, c := range choices {
		node := &sessionThread{choice: c, latest: c.info.Modified}
		nodes = append(nodes, node)
		byPath[sessionPathKey(c.info.Path)] = node
	}
	var roots []*sessionThread
	for _, node := range nodes {
		parent := byPath[sessionPathKey(node.choice.info.ParentSession)]
		if parent == nil || parent == node {
			roots = append(roots, node)
		} else {
			parent.children = append(parent.children, node)
		}
	}
	for _, root := range roots {
		root.updateActivity()
	}
	rows := make([]treeRow, 0, len(nodes))
	var visit func([]*sessionThread, int)
	visit = func(group []*sessionThread, depth int) {
		slices.SortStableFunc(group, func(a, b *sessionThread) int { return b.latest.Compare(a.latest) })
		for _, node := range group {
			node.visited = true
			row := node.choice.row
			if depth > 0 {
				row.text = strings.Repeat("  ", min(depth-1, 8)) + "↳ " + row.text
			}
			rows = append(rows, row)
			visit(node.children, depth+1)
		}
	}
	visit(roots, 0)
	// A cycle in an imported parent chain has no root. Keep its sessions visible.
	for _, node := range nodes {
		if !node.visited {
			rows = append(rows, node.choice.row)
		}
	}
	return rows
}

func (n *sessionThread) updateActivity() {
	for _, child := range n.children {
		child.updateActivity()
		if child.latest.After(n.latest) {
			n.latest = child.latest
		}
	}
}
