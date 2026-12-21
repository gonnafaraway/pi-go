package pienv

import "testing"

func TestWatchBackpressure(t *testing.T) {
	w := Watcher{changes: make(chan FileChange, 2)}
	for range 3 {
		w.enqueue(FileChange{Kind: "paths", Paths: []string{"a"}})
	}
	if (<-w.Changes()).Kind != "overflow" {
		t.Fatal("silently dropped changes")
	}
}
