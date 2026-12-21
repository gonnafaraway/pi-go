package durable

import (
	"testing"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

func TestLengthCheckpoint(t *testing.T) {
	var s checkpoint
	s.response(
		pi.Message{
			StopReason: "length",
			Content: []pi.Block{
				{Type: "toolCall", ID: "a", Name: "step"},
				{Type: "toolCall", ID: "b", Name: "step"},
			},
		},
		nil,
	)
	if len(s.Pending) != 0 || len(s.Messages) != 3 || s.Messages[0].StopReason != "length" || !s.Messages[1].IsError ||
		!s.Messages[2].IsError {
		t.Fatal(s)
	}
}
