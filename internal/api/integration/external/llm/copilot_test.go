package llm

import (
	"net/http"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestCopilotHeaders(t *testing.T) {
	r := &http.Request{Header: http.Header{}}
	copilotHeaders(
		r,
		[]agent.Message{{Role: "user", Content: []agent.Block{{Type: "image"}}}, {Role: "toolResult"}},
		"test",
	)
	if r.Header.Get("X-Initiator") != "agent" || r.Header.Get("Copilot-Vision-Request") != "true" ||
		r.Header.Get("Authorization") != "Bearer test" {
		t.Fatal("bad headers")
	}
}
