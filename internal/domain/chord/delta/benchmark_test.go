package delta

import (
	"strings"
	"testing"
)

func BenchmarkReplay(b *testing.B) {
	original := map[string]any{"text": strings.Repeat("x", 65536)}
	base := map[string]any{"messages": []any{original}}
	batch := make(Batch, 256)
	for i := range batch {
		batch[i] = Op{"a", []any{"messages", 0, "text"}, "abcd"}
	}
	for b.Loop() {
		value, err := Apply(base, batch)
		if err != nil {
			b.Fatal(err)
		}
		updated := value.(map[string]any)["messages"].([]any)[0].(map[string]any)
		if len(updated["text"].(string)) != 66560 || len(original["text"].(string)) != 65536 {
			b.Fatal("unexpected reply length")
		}
	}
}
