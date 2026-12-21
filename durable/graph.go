package durable

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"
)

// TaskGraph only exposes scheduling metadata. No prompts, answers, tool
// arguments or application documents are returned to observers.
type TaskGraph struct {
	Revision uint64     `json:"revision"`
	Tasks    []TaskNode `json:"tasks"`
}

type TaskNode struct {
	Kind           string      `json:"kind,omitempty"`
	Signals        []SignalKey `json:"signals,omitempty"`
	Until          int64       `json:"until,omitempty"`
	ID             string      `json:"id"`
	ConversationID string      `json:"conversationId"`
	Parent         string      `json:"parent,omitempty"`
	Status         string      `json:"status"`
	Phase          string      `json:"phase"`
}

func (h *Harness) TaskGraph() (TaskGraph, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.graph()
}

func (h *Harness) graph() (TaskGraph, error) {
	if h.closed {
		return TaskGraph{}, ErrClosed
	}
	if h.failed != nil {
		return TaskGraph{}, h.failed
	}
	if h.options.ReadOnly {
		rows, err := h.storage.load()
		if err != nil {
			return TaskGraph{}, err
		}
		h.rows = rows
	}
	g := TaskGraph{Tasks: []TaskNode{}}
	for _, id := range slices.Sorted(maps.Keys(h.rows)) {
		var row struct {
			ID, Parent, Phase string
			Task              *struct{ Kind, Phase string }
			Sleep             *sleepState
			Format            int
			Revision          uint64
			Active            []string
			Queue             []struct{ ID string }
		}
		if err := json.Unmarshal(h.rows[id], &row); err != nil {
			return TaskGraph{}, err
		}
		if row.Format != 1 || row.ID != id {
			return TaskGraph{}, errors.New("invalid graph checkpoint")
		}
		// Checkpoint revisions only grow and conversations are never deleted.
		// Their sum works across separate readers and survives process restarts.
		g.Revision += row.Revision
		status := "running"
		if row.Phase == "completing" {
			status = row.Phase
		}
		for _, active := range row.Active {
			node := TaskNode{ID: active, ConversationID: id, Parent: row.Parent, Status: status, Phase: row.Phase}
			if row.Task != nil {
				node.Kind = row.Task.Kind
				if row.Phase == "task" {
					node.Phase = row.Task.Phase
				}
			}
			if row.Sleep != nil && active == row.Active[0] {
				node.Status = "sleeping"
				node.Signals = row.Sleep.Signals
				node.Until = row.Sleep.Until
			}
			g.Tasks = append(g.Tasks, node)
		}
		for _, queued := range row.Queue {
			g.Tasks = append(
				g.Tasks,
				TaskNode{ID: queued.ID, ConversationID: id, Parent: row.Parent, Status: "pending", Phase: "queue"},
			)
		}
	}
	return g, nil
}

// WatchTaskGraph waits for a commit newer than after. Read-only harnesses
// poll their backing store so a different process can drive the work.
func (h *Harness) WatchTaskGraph(ctx context.Context, after uint64) (TaskGraph, error) {
	for {
		h.mu.Lock()
		g, err := h.graph()
		changed := h.changed
		h.mu.Unlock()
		if err != nil || g.Revision > after {
			return g, err
		}
		var tick <-chan time.Time
		if h.options.ReadOnly {
			tick = time.After(100 * time.Millisecond)
		}
		select {
		case <-ctx.Done():
			return TaskGraph{}, ctx.Err()
		case <-changed:
		case <-tick:
		}
	}
}
