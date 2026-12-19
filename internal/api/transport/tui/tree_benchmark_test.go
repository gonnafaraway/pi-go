package tui

import (
	"fmt"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func BenchmarkOpenTree(b *testing.B) {
	log := new(session.Log)
	for i := range 4096 {
		msg := agent.Message{
			Role:    "user",
			Content: agent.Text(fmt.Sprintf("Task %d\nReview the current changes and run the test suite.", i)),
		}
		if err := log.Append(msg); err != nil {
			b.Fatal(err)
		}
	}
	s := &screen{log: log}
	b.ReportAllocs()
	for b.Loop() {
		s.openTree("/tree")
		if len(s.picker.rows) != 4096 || s.picker.cursor != 4095 {
			b.Fatal(s.picker.cursor)
		}
	}
}
