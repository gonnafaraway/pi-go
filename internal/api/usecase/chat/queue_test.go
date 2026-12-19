package chat

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestQueuedImages(t *testing.T) {
	var q Queue
	for _, text := range []string{"later", "first", "second"} {
		input := Input{Text: text, Images: []agent.Block{{Type: "image", Data: text}}}
		if err := q.AddInput(input, text == "later"); err != nil {
			t.Fatal(err)
		}
		input.Images[0].Data = "mutated"
	}
	if err := q.SetMode(false, "all"); err != nil {
		t.Fatal(err)
	}
	batch := q.NextInputs(false)
	if len(batch) != 2 || batch[0].Images[0].Data != "first" || batch[1].Images[0].Data != "second" {
		t.Fatal(batch)
	}
	if len(q.NextInputs(false)) > 0 {
		t.Fatal("premature follow-up")
	}
	batch = q.NextInputs(true)
	if len(batch) != 1 || batch[0].Images[0].Data != "later" {
		t.Fatal(batch)
	}
	if _, _, n := q.State(); n != 0 {
		t.Fatal(n)
	}
}
