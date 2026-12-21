package plan

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestDependencyScheduling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ready := make(chan int, 2)
	release := make(chan struct{})
	go func() { <-ready; <-ready; close(release) }()
	nodes := []Node{{ID: "join", After: []string{"a", "b"}}, {ID: "b"}, {ID: "a"}}
	got, err := Run(ctx, nodes, 2, func(ctx context.Context, i int) (int, error) {
		if i != 0 {
			ready <- i
		}
		select {
		case <-release:
			return i, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	})
	if err != nil || !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatal(got, err)
	}
}

func TestInvalidGraphNeverRuns(t *testing.T) {
	for _, nodes := range [][]Node{{{ID: "first"}, {ID: "x", After: []string{"x"}}}, {{ID: "a"}, {ID: "a"}}, {{ID: "a", After: []string{"b"}}}, {{}}} {
		if _, err := Run(
			t.Context(),
			nodes,
			2,
			func(context.Context, int) (int, error) { panic("dispatched") },
		); err == nil {
			t.Fatal(nodes)
		}
	}
}

func TestFailedParent(t *testing.T) {
	stop := errors.New("stop")
	_, err := Run(
		t.Context(),
		[]Node{{ID: "x"}, {ID: "y", After: []string{"x"}}},
		2,
		func(_ context.Context, i int) (int, error) {
			if i != 0 {
				panic("dependent job ran")
			}
			return 0, stop
		},
	)
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
}
