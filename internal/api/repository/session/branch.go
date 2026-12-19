package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Entry retains its original JSON so cloning preserves extension-specific fields.
type Entry struct {
	Usage         *agent.Usage    `json:"usage,omitempty"`
	Provider      string          `json:"provider,omitempty"`
	ModelID       string          `json:"modelId,omitempty"`
	ThinkingLevel string          `json:"thinkingLevel,omitempty"`
	TargetID      string          `json:"targetId,omitempty"`
	Label         string          `json:"label,omitempty"`
	Replacement   json.RawMessage `json:"replacement,omitempty"`
	Content       json.RawMessage `json:"content,omitempty"`
	Type          string          `json:"type"`
	ID            string          `json:"id"`
	Parent        *string         `json:"parentId"`
	Timestamp     string          `json:"timestamp"`
	Message       *agent.Message  `json:"message,omitempty"`
	Version       int             `json:"version,omitempty"`
	CWD           string          `json:"cwd,omitempty"`
	Name          string          `json:"name,omitempty"`
	ParentSession string          `json:"parentSession,omitempty"`
	Summary       string          `json:"summary,omitempty"`
	FirstKept     string          `json:"firstKeptEntryId,omitempty"`
	TokensBefore  int             `json:"tokensBefore,omitempty"`
	CustomType    string          `json:"customType,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	raw           json.RawMessage
}

func (e Entry) MarshalJSON() ([]byte, error) {
	if e.raw != nil {
		return e.raw, nil
	}
	type plain Entry
	return json.Marshal(plain(e))
}

type Node struct {
	Entry    Entry   `json:"entry"`
	Children []*Node `json:"children"`
}

func (l *Log) Leaf() *string { return l.parent }

func (l *Log) Entries(since string) ([]Entry, error) {
	start := 0
	if since != "" {
		index := slices.IndexFunc(l.entries, func(e Entry) bool { return e.ID == since })
		if index < 0 {
			return nil, fmt.Errorf("entry not found: %s", since)
		}
		start = index + 1
	}
	return append([]Entry{}, l.entries[start:]...), nil
}

func (l *Log) Tree() []*Node {
	roots := []*Node{}
	nodes := map[string]*Node{}
	for _, e := range l.entries {
		n := &Node{Entry: e, Children: []*Node{}}
		nodes[e.ID] = n
		if e.Parent == nil {
			roots = append(roots, n)
			continue
		}
		parent := nodes[*e.Parent]
		parent.Children = append(parent.Children, n)
	}
	return roots
}

func (l *Log) branch(id *string) []Entry {
	var path []Entry
	for i := len(l.entries) - 1; i >= 0 && id != nil; i-- {
		e := l.entries[i]
		if e.ID == *id {
			path = append(path, e)
			id = e.Parent
		}
	}
	slices.Reverse(path)
	return path
}

func (l *Log) LoadedTools() []string {
	for _, e := range slices.Backward(l.branch(l.parent)) {
		if e.Type == "custom" && e.CustomType == "tool-search" {
			var names []string
			if json.Unmarshal(e.Data, &names) == nil {
				return names
			}
		}
	}
	return nil
}

func (l *Log) SaveTools(names []string) error {
	data, err := json.Marshal(names)
	if err != nil {
		return err
	}
	return l.appendEntry(Entry{Type: "custom", CustomType: "tool-search", Data: data})
}

func (l *Log) LoadCode() json.RawMessage {
	values := make(map[string]json.RawMessage)
	for _, e := range l.branch(l.parent) {
		if e.Type != "custom" || e.CustomType != "codemode-store" {
			continue
		}
		var changes struct {
			Set    map[string]json.RawMessage
			Delete []string
		}
		if json.Unmarshal(e.Data, &changes) != nil || changes.Set == nil || changes.Delete == nil {
			continue
		}
		for k, v := range changes.Set {
			values[k] = v
		}
		for _, k := range changes.Delete {
			delete(values, k)
		}
	}
	data, _ := json.Marshal(values)
	return data
}

func (l *Log) SaveCode(data json.RawMessage) error {
	return l.appendEntry(Entry{Type: "custom", CustomType: "codemode-store", Data: data})
}

func (l *Log) History() []agent.Message {
	path := project(l.branch(l.parent))
	var history []agent.Message
	for i := len(path) - 1; i >= 0; i-- {
		e := path[i]
		if e.Type != "compaction" {
			continue
		}
		history = append(
			history,
			agent.Message{Role: "user", Content: agent.Text("Summary of previous conversation:\n" + e.Summary)},
		)
		start := i
		for j := 0; j < i; j++ {
			if path[j].ID == e.FirstKept {
				start = j
				break
			}
		}
		path = path[start:]
		break
	}
	for _, e := range path {
		if e.Type == "branch_summary" {
			history = append(history, agent.Message{Role: "user", Content: agent.Text(e.Summary)})
		}
		if e.Message != nil {
			m := *e.Message
			if m.Role == "bashExecution" {
				if m.ExcludeFromContext || m.ShellResult == nil {
					continue
				}
				m = agent.Message{Role: "user", Timestamp: m.Timestamp, Content: agent.Text(m.Transcript(m.Command))}
			}
			if m.Role == "custom" {
				m.Role = "user"
			}
			history = append(history, m)
		}
	}
	return history
}

func (l *Log) remember(e Entry) {
	l.entries = append(l.entries, e)
	l.parent = &e.ID
	if e.Type == "session_info" {
		l.Name = e.Name
	}
}

func (l *Log) appendEntry(e Entry) error {
	if l.legacy {
		if err := l.materialize(); err != nil {
			return err
		}
	}
	if e.ID == "" {
		var b [8]byte
		rand.Read(b[:])
		e.ID = hex.EncodeToString(b[:])
		e.Parent = l.parent
		e.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if l.Path != "" {
		if err := l.write(e, os.O_APPEND); err != nil {
			return err
		}
	}
	l.remember(e)
	return nil
}

func (l *Log) SaveSummary(summary string, keep, tokens int, usage *agent.Usage) (string, error) {
	path := l.branch(l.parent)
	for i := len(path) - 1; i >= 0; i-- {
		if path[i].Message == nil {
			continue
		}
		keep--
		if keep == 0 {
			return path[i].ID, l.appendEntry(
				Entry{Type: "compaction", Summary: summary, FirstKept: path[i].ID, TokensBefore: tokens, Usage: usage},
			)
		}
	}
	return "", errors.New("compaction boundary missing")
}

func (l *Log) Rename(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("session name cannot be empty")
	}
	return l.appendEntry(Entry{Type: "session_info", Name: name})
}

func (l *Log) New(parent string) (*Log, error) {
	next, _, err := open(filepath.Dir(l.Path), "", false, l.Path == "", parent, "")
	return next, err
}

func Load(file string) (*Log, error) {
	l := &Log{Path: file}
	if _, err := l.load(); err != nil {
		return nil, err
	}
	return l, nil
}

// Fork copies the selected path into a separate session. A user-message fork
// returns the selected prompt for editing and excludes it from the new log.
func (l *Log) Fork(id string, clone bool) (*Log, string, error) {
	return l.fork(id, clone, filepath.Dir(l.Path), "")
}

func (l *Log) fork(id string, clone bool, dir, target string) (*Log, string, error) {
	leaf := l.parent
	var text string
	if clone {
		if leaf == nil {
			return nil, "", errors.New("cannot clone an empty session")
		}
	} else {
		i := slices.IndexFunc(l.entries, func(e Entry) bool { return e.ID == id })
		if i < 0 || l.entries[i].Message == nil || l.entries[i].Message.Role != "user" {
			return nil, "", errors.New("expected user entry ID")
		}
		e := l.entries[i]
		leaf = e.Parent
		text = Text(*e.Message)
	}
	next, _, err := open(dir, "", false, l.Path == "", l.Path, target)
	if err != nil {
		return nil, "", err
	}
	for _, e := range l.branch(leaf) {
		if err := next.appendEntry(e); err != nil {
			return nil, "", err
		}
	}
	return next, text, nil
}

func Text(m agent.Message) string {
	var parts []string
	for _, b := range m.Content {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
