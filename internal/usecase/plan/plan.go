// Package plan schedules explicitly independent operations.
package plan

import (
	"context"
	"errors"
	"fmt"
)

type Node struct {
	ID    string
	After []string
}

// Run checks the entire graph before starting work. A result always occupies
// its input position, even when later jobs finish first.
func Run[T any](ctx context.Context, nodes []Node, limit int, call func(context.Context, int) (T, error)) ([]T, error) {
	if limit < 1 {
		return nil, errors.New("concurrency must be positive")
	}
	edges, degree, err := graph(nodes)
	if err != nil {
		return nil, err
	}
	results := make([]T, len(nodes))
	var ready []int
	for i, n := range degree {
		if n == 0 {
			ready = append(ready, i)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type completion struct {
		index int
		err   error
	}
	done := make(chan completion, min(limit, len(nodes)))
	var running int
	for len(ready) > 0 || running > 0 {
		for err == nil && ctx.Err() == nil && running < limit && len(ready) > 0 {
			i := ready[0]
			ready = ready[1:]
			running++
			go func() { value, e := call(ctx, i); results[i] = value; done <- completion{i, e} }()
		}
		if running == 0 {
			break
		}
		r := <-done
		running--
		if r.err != nil && err == nil {
			err = fmt.Errorf("step %q: %w", nodes[r.index].ID, r.err)
			cancel()
		}
		if err != nil || ctx.Err() != nil {
			ready = nil
			continue
		}
		for _, j := range edges[r.index] {
			degree[j]--
			if degree[j] == 0 {
				ready = append(ready, j)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func graph(nodes []Node) ([][]int, []int, error) {
	ids := make(map[string]int, len(nodes))
	for i, n := range nodes {
		if _, ok := ids[n.ID]; ok || n.ID == "" {
			return nil, nil, fmt.Errorf("missing or duplicate step ID %q", n.ID)
		}
		ids[n.ID] = i
	}
	edges := make([][]int, len(nodes))
	degree := make([]int, len(nodes))
	for i, n := range nodes {
		for _, id := range n.After {
			p, ok := ids[id]
			if !ok {
				return nil, nil, fmt.Errorf("unknown dependency %q", id)
			}
			edges[p] = append(edges[p], i)
			degree[i]++
		}
	}
	seen := make([]bool, len(nodes))
	active := make([]bool, len(nodes))
	var cycle func(int) bool
	cycle = func(i int) bool {
		if seen[i] {
			return active[i]
		}
		seen[i], active[i] = true, true
		for _, j := range edges[i] {
			if cycle(j) {
				return true
			}
		}
		active[i] = false
		return false
	}
	for i := range nodes {
		if cycle(i) {
			return nil, nil, errors.New("cyclic dependencies")
		}
	}
	return edges, degree, nil
}
