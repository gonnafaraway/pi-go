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
	TargetID         string
	CommonAncestorID *string
	Entries          []*Entry
	messages         []agent.Message
	Draft            string
	log              *Log
	from, target     *string
	revision         int
	files            branchFiles
}

func (l *Log) PlanMove(id string) (*BranchMove, error) {
	next := *l
	draft, err := next.Navigate(id)
	if err != nil {
		return nil, err
	}
	move := &BranchMove{
		TargetID: id,
		log:      l,
		from:     l.parent,
		target:   next.parent,
		Draft:    draft,
		revision: len(l.entries),
	}
	left, right := l.branchRefs(l.parent), l.branchRefs(next.parent)
	for len(left) > 0 && len(right) > 0 && left[0] == right[0] {
		move.CommonAncestorID = &left[0].ID
		left, right = left[1:], right[1:]
	}
	move.Entries = left
	if move.Entries == nil {
		move.Entries = []*Entry{}
	}
	return move, nil
}

// Messages projects the outgoing branch only if the caller needs a model
// summary. A cancelled move or a supplied summary needs no transcript copy.
func (m *BranchMove) Messages() []agent.Message {
	if m.messages == nil {
		m.messages = []agent.Message{}
		m.collect(projectEntries(m.Entries, contextEdits(m.Entries), true))
	}
	return m.messages
}

func (m *BranchMove) collect(path []*Entry) {
	read, modified := map[string]bool{}, map[string]bool{}
	for _, entry := range path {
		switch entry.Type {
		case "compaction", "branch_summary":
			m.messages = append(m.messages, agent.Message{Role: "user", Content: agent.Text(entry.Summary)})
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
			m.messages = append(m.messages, msg)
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

// SameLeaf excludes a user message that restores a draft at its parent.
func (m *BranchMove) SameLeaf() bool {
	return m.from != nil && m.target != nil && *m.from == m.TargetID && *m.target == m.TargetID
}

// Select activates the planned destination without adding a checkpoint.
func (m *BranchMove) Select() error {
	if len(m.log.entries) != m.revision || m.log.parent != m.from {
		return errors.New("session changed during navigation")
	}
	m.log.parent = m.target
	return nil
}

// Commit appends the summary at the destination. A failed write leaves the
// source active. Reject stale plans if another operation changed this log.
func (m *BranchMove) Commit(summary string, usage *agent.Usage) error {
	m.Messages()
	details, err := json.Marshal(m.files)
	if err != nil {
		return err
	}
	return m.commit(Entry{Summary: summary, Details: details, Usage: usage})
}

func (m *BranchMove) CommitExtension(summary string, details json.RawMessage, usage *agent.Usage) error {
	return m.commit(Entry{Summary: summary, Details: details, Usage: usage, FromHook: true})
}

func (m *BranchMove) commit(entry Entry) error {
	if strings.TrimSpace(entry.Summary) == "" || m.from == nil {
		return errors.New("missing branch summary or source")
	}
	if err := m.Select(); err != nil {
		return err
	}
	entry.Type = "branch_summary"
	entry.FromID = *m.from
	if err := m.log.appendEntry(entry); err != nil {
		m.log.parent = m.from
		return err
	}
	return nil
}
