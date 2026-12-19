package session

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type branchFiles struct {
	Read     []string `json:"readFiles"`
	Modified []string `json:"modifiedFiles"`
}

// BranchMove captures both ends of a navigation without changing the selected leaf.
type BranchMove struct {
	Messages     []agent.Message
	Draft        string
	log          *Log
	from, target *string
	revision     int
	files        branchFiles
}

func (l *Log) PlanMove(id string) (*BranchMove, error) {
	next := *l
	draft, err := next.Navigate(id)
	if err != nil {
		return nil, err
	}
	move := &BranchMove{log: l, from: l.parent, target: next.parent, Draft: draft, revision: len(l.entries)}
	left, right := l.branchRefs(l.parent), l.branchRefs(next.parent)
	for len(left) > 0 && len(right) > 0 && left[0] == right[0] {
		left, right = left[1:], right[1:]
	}
	path := projectEntries(left, contextEdits(left), true)
	move.collect(path)
	return move, nil
}

func (m *BranchMove) collect(path []*Entry) {
	read, modified := map[string]bool{}, map[string]bool{}
	for _, entry := range path {
		switch entry.Type {
		case "compaction", "branch_summary":
			m.Messages = append(m.Messages, agent.Message{Role: "user", Content: agent.Text(entry.Summary)})
			var prior branchFiles
			if entry.Type == "branch_summary" && !entry.FromHook && json.Unmarshal(entry.Details, &prior) == nil {
				for _, p := range prior.Read {
					read[p] = true
				}
				for _, p := range prior.Modified {
					modified[p] = true
				}
			}
		default:
			msg := *entry.Message
			switch msg.Role {
			case "toolResult":
				continue
			case "bashExecution":
				msg = agent.Message{Role: "user", Content: agent.Text(msg.Transcript(msg.Command))}
			case "custom":
				msg.Role = "user"
			case "assistant":
				collectPaths(msg.Content, read, modified)
			}
			m.Messages = append(m.Messages, msg)
		}
	}
	for path := range modified {
		delete(read, path)
	}
	m.files = branchFiles{Read: slices.Sorted(maps.Keys(read)), Modified: slices.Sorted(maps.Keys(modified))}
	if m.files.Read == nil {
		m.files.Read = []string{}
	}
	if m.files.Modified == nil {
		m.files.Modified = []string{}
	}
}

func collectPaths(blocks []agent.Block, read, modified map[string]bool) {
	for _, block := range blocks {
		if block.Type != "toolCall" {
			continue
		}
		var args struct{ Path string }
		if json.Unmarshal(block.Arguments, &args) != nil || args.Path == "" {
			continue
		}
		switch block.Name {
		case "read":
			read[args.Path] = true
		case "write", "edit":
			modified[args.Path] = true
		}
	}
}

// Commit appends the summary at the destination. A failed write leaves the
// source active. Reject stale plans if another operation changed this log.
func (m *BranchMove) Commit(summary string, usage *agent.Usage) error {
	l := m.log
	if len(l.entries) != m.revision || l.parent != m.from {
		return errors.New("session changed during navigation")
	}
	if strings.TrimSpace(summary) == "" || m.from == nil {
		return errors.New("missing branch summary or source")
	}
	details, err := json.Marshal(m.files)
	if err != nil {
		return err
	}
	l.parent = m.target
	err = l.appendEntry(
		Entry{Type: "branch_summary", FromID: *m.from, Summary: summary, Details: details, Usage: usage},
	)
	if err != nil {
		l.parent = m.from
	}
	return err
}
