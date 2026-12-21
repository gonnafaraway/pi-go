package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

// Entry retains its original JSON so cloning preserves extension-specific fields.
type Entry struct {
	SystemMessage *agent.Message  `json:"systemMessage,omitempty"`
	Kind          string          `json:"kind,omitempty"`
	Model         string          `json:"model,omitempty"`
	Note          string          `json:"note,omitempty"`
	FromID        string          `json:"fromId,omitempty"`
	FromHook      bool            `json:"fromHook,omitempty"`
	Details       json.RawMessage `json:"details,omitempty"`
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
	Display       *bool           `json:"display,omitempty"`
	CustomType    string          `json:"customType,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	raw           json.RawMessage
}

func (e Entry) MarshalJSON() ([]byte, error) {
	if e.raw != nil {
		return e.raw, nil
	}
	type plain Entry
	if e.Message != nil && (e.Message.Role == "system" || e.Message.Role == "assistant") {
		return json.Marshal(struct {
			plain
			Message any `json:"message"`
		}{plain(e), e.Message.Wire()})
	}
	return json.Marshal(plain(e))
}

type Node struct {
	Entry    Entry   `json:"entry"`
	Children []*Node `json:"children"`
}

func (l *Log) Leaf() *string { return l.parent }

// View fixes the leaf and the immutable journal prefix at a publication boundary.
// Only the writer creates views. Later appends never mutate published entries.
type View struct {
	entries []Entry
	Leaf    *string
}

func (l *Log) View() View { return View{entries: slices.Clip(l.entries), Leaf: l.parent} }

func (l *Log) Entries(since string) ([]Entry, error) {
	if since == "" {
		return l.View().Entries(nil)
	}
	return l.View().Entries(&since)
}

func (l View) Entries(since *string) ([]Entry, error) {
	start := 0
	if since != nil {
		index := slices.IndexFunc(l.entries, func(e Entry) bool { return e.ID == *since })
		if index < 0 {
			return nil, fmt.Errorf("entry not found: %s", *since)
		}
		start = index + 1
	}
	return append([]Entry{}, l.entries[start:]...), nil
}

func (l *Log) Tree() []*Node { return l.View().Tree() }

func (l View) Tree() []*Node {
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

// ancestors walks the active path from the leaf towards the root. Entries
// belong to the log and must be treated as read-only.
func (l *Log) ancestors(leaf *string) iter.Seq[*Entry] {
	return func(yield func(*Entry) bool) {
		id := leaf
		for i := len(l.entries) - 1; i >= 0 && id != nil; i-- {
			e := &l.entries[i]
			if e.ID != *id {
				continue
			}
			if !yield(e) {
				return
			}
			id = e.Parent
		}
	}
}

// branchRefs returns a private slice of read-only entries in chronological order.
func (l *Log) branchRefs(id *string) []*Entry {
	path := slices.Collect(l.ancestors(id))
	slices.Reverse(path)
	return path
}

func (l *Log) branch(id *string) []Entry {
	refs := l.branchRefs(id)
	path := make([]Entry, len(refs))
	for i, e := range refs {
		path[i] = *e
	}
	return path
}

func (l *Log) LoadedTools() []string {
	for e := range l.ancestors(l.parent) {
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
	for _, e := range l.branchRefs(l.parent) {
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
	path, checkpoint := l.contextBranch()
	var history []agent.Message
	if len(path) > 0 {
		history = make([]agent.Message, 0, len(path)+1)
	}
	if checkpoint != nil {
		if m := checkpoint.SystemMessage; m != nil && m.Role == "system" {
			history = append(history, *m)
		}
		history = append(history, checkpoint.summaryMessage())
	}
	for _, e := range path {
		if e.Type == "branch_summary" {
			history = append(history, e.summaryMessage())
		}
		if e.Message == nil {
			continue
		}
		m := *e.Message
		if m.Role == "bashExecution" {
			m = agent.Message{
				Role:        "user",
				Timestamp:   m.Timestamp,
				Content:     agent.Text(m.Transcript(m.Command)),
				ShellSource: new(m),
			}
		}
		if m.Role == "custom" {
			m.Role = "user"
		}
		history = append(history, m)
	}
	return history
}

func (e *Entry) summaryMessage() agent.Message {
	stamp, _ := time.Parse(time.RFC3339Nano, e.Timestamp)
	source := &agent.ContextSummary{
		Role:      "branchSummary",
		Summary:   e.Summary,
		Timestamp: stamp.UnixMilli(),
		FromID:    e.FromID,
	}
	text := e.Summary
	if e.Type == "compaction" {
		text = "Summary of previous conversation:\n" + text
		source.Role = "compactionSummary"
		source.TokensBefore = new(e.TokensBefore)
		if !e.FromHook && len(e.Details) > 0 {
			var files agent.CompactionDetails
			if json.Unmarshal(e.Details, &files) == nil {
				source.Files = &files
			}
		}
	}
	return agent.Message{Role: "user", Content: agent.Text(text), Summary: source}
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

func (l *Log) SaveCompaction(keep int, result agent.Compaction) (string, error) {
	var details json.RawMessage
	if result.Details != nil {
		raw, err := json.Marshal(result.Details)
		if err != nil {
			return "", err
		}
		details = raw
	}
	path, checkpoint := l.contextBranch()
	var state agent.SystemState
	if checkpoint != nil {
		state.Apply(checkpoint.SystemMessage)
	}
	for _, item := range path {
		state.Apply(item.Message)
	}
	system := state.Checkpoint()
	if system != nil {
		system.Timestamp = time.Now().UnixMilli()
	}
	if keep <= 0 || keep > len(path) {
		return "", errors.New("compaction boundary missing")
	}
	first := path[len(path)-keep].ID
	return first, l.appendEntry(Entry{
		Type:          "compaction",
		Summary:       result.Summary,
		FirstKept:     first,
		TokensBefore:  result.TokensBefore,
		Usage:         result.Usage,
		Details:       details,
		SystemMessage: system,
	})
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
	return LoadContext(context.Background(), file)
}

func LoadContext(ctx context.Context, file string) (*Log, error) {
	l := &Log{Path: file}
	if err := l.readEntries(ctx, nil); err != nil {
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
	if len(m.Content) == 1 && m.Content[0].Type == "text" {
		return m.Content[0].Text
	}
	var parts []string
	for _, b := range m.Content {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
