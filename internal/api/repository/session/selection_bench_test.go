package session

import (
	"strconv"
	"testing"
)

// A long branch with an older level and a recent model exercises the full scan.
func BenchmarkSelection(b *testing.B) {
	log := new(Log)
	for i := range 10_000 {
		id := strconv.Itoa(i)
		e := Entry{ID: id, Parent: log.parent, Type: "custom"}
		switch i {
		case 0:
			e.Type, e.ThinkingLevel = "thinking_level_change", "high"
		case 9999:
			e.Type, e.Provider, e.ModelID = "model_change", "lab", "current"
		}
		log.entries = append(log.entries, e)
		log.parent = &id
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := log.Selection(); got.ID != "current" || got.Thinking != "high" {
			b.Fatal("unexpected selection")
		}
	}
}
