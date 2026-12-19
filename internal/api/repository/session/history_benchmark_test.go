package session

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func BenchmarkSessionHistory(b *testing.B) {
	log := new(Log)
	for range 4096 {
		if err := log.Append(agent.Message{Role: "user", Content: agent.Text("value")}); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if len(log.History()) != 4096 {
			b.Fatal("lost entries")
		}
	}
}
