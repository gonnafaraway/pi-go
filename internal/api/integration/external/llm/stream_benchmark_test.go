package llm

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func BenchmarkStreamSnapshots(b *testing.B) {
	for b.Loop() {
		var last *agent.Message
		u := updates{indices: map[streamKey]int{}, emit: func(e agent.Update) { last = e.Partial }}
		for range 4096 {
			u.push(0, "text", "0123456789abcdef", "", "")
		}
		if len(last.Content[0].Text) != 65536 {
			b.Fatal("incomplete text")
		}
	}
}
