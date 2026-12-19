package session

import (
	"fmt"
	"slices"
	"testing"
)

func TestTreeDisplayOrder(t *testing.T) {
	log := new(Log)
	for _, tc := range []struct{ id, parent string }{
		{"a", ""}, {"b", "a"}, {"c", "b"}, {"d", "a"}, {"e", "b"}, {"f", "d"}, {"g", ""}, {"h", "g"},
	} {
		var parent *string
		if tc.parent != "" {
			parent = &tc.parent
		}
		log.remember(Entry{ID: tc.id, Parent: parent})
	}
	var got []string
	log.WalkTree(func(e *Entry, depth int) { got = append(got, fmt.Sprintf("%s%d", e.ID, depth)) })
	if !slices.Equal(got, []string{"a0", "b1", "c2", "e2", "d1", "f1", "g0", "h0"}) {
		t.Fatal(got)
	}
}
