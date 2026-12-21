package filewatch

import (
	"slices"
	"testing"
)

func TestUTF16PathOrder(t *testing.T) {
	paths := changedPaths(watchSnapshot{}, watchSnapshot{}, map[string]bool{"\ue000": true, "🌍": true, "a": true})
	if !slices.Equal(paths, []string{"a", "🌍", "\ue000"}) {
		t.Fatal(paths)
	}
}
