package durable_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
	"github.com/gonnafaraway/pi-go/sdk/telemetry"
)

func TestTraceAcrossProviderCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(
			w,
			`data: {"choices":[{"delta":{"content":"private-answer"}}],"usage":{"prompt_tokens":12,"completion_tokens":4}}`,
		)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	mem := new(telemetry.Memory)
	model := pi.Client{
		HTTP:     server.Client(),
		BaseURL:  server.URL,
		Key:      "private-key",
		Model:    "chat-latest",
		Provider: "openai",
	}
	h := open(t, "", durable.Options{Model: model, Telemetry: mem})
	sub, err := h.Root().Submit(durable.Input{Text: "private-input"})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := sub.Wait(t.Context()); err != nil || result.Status != "done" {
		t.Fatal(result, err)
	}
	records := mem.Spans()
	if len(records) != 3 || len(mem.Measurements("pi.ai.tokens")) != 4 || len(mem.Measurements("pi.ai.cost")) != 1 {
		t.Fatal(records)
	}
	for _, r := range records {
		if r.Context["pi-memory-trace"] != records[0].Context["pi-memory-trace"] {
			t.Fatal("trace interrupted")
		}
	}
	data, err := json.Marshal([]any{records, mem.Measurements("")})
	if err != nil || strings.Contains(string(data), "private-") {
		t.Fatal("recorded request or response content", err)
	}
}
