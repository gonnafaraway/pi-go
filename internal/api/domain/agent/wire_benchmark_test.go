package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

type byteCounter int

func (c *byteCounter) Write(p []byte) (int, error) {
	*c += byteCounter(len(p))
	return len(p), nil
}

func BenchmarkWireStream(b *testing.B) {
	const fragment = "0123456789abcdef"
	text := strings.Repeat(fragment, 1024)
	events := make([]Event, 0, 1024)
	for end := len(fragment); end <= len(text); end += len(fragment) {
		partial := &Message{Role: "assistant", Content: Text(text[:end])}
		events = append(events, Event{
			Type: "message_update", Message: partial, Delta: fragment,
			AssistantMessageEvent: &Update{Type: "text_delta", Partial: partial, Delta: fragment},
		})
	}
	var size byteCounter
	enc := json.NewEncoder(&size)
	b.ReportAllocs()
	for b.Loop() {
		size = 0
		for _, event := range events {
			if err := enc.Encode(event.Wire()); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.ReportMetric(float64(size), "wire-B/op")
}
