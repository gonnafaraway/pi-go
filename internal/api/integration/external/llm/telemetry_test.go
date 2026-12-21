package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/telemetry"
)

func TestRequestTelemetry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(
			w,
			`data: {"id":"response-1","choices":[{"delta":{"content":"Привет 🌎"},"finish_reason":"length"}],"usage":{"prompt_tokens":12,"completion_tokens":4}}`,
		)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), BaseURL: server.URL, Provider: "openai", Model: "chat-latest"}
	for _, stream := range []bool{false, true} {
		mem := new(telemetry.Memory)
		ctx := telemetry.WithAdapter(t.Context(), mem)
		history := []agent.Message{{Role: "user", Content: agent.Text("private input")}}
		var err error
		var text string
		if stream {
			_, err = client.Stream(ctx, history, nil, func(u agent.Update) {
				if u.Type == "text_delta" {
					text += u.Delta
				}
			})
		} else {
			_, err = client.Complete(ctx, history, nil, func(delta string) { text += delta })
		}
		if err != nil || text != "Привет 🌎" {
			t.Fatal(text, err)
		}
		spans := mem.Spans()
		if len(spans) != 1 || len(spans[0].Events) != 2 || spans[0].Events[0].Name != "pi.ai.first_chunk" {
			t.Fatal(spans)
		}
		block := spans[0].Events[1]
		if block.Name != "pi.ai.block" || block.Attributes["chars"] != 9 || block.Attributes["type"] != "text" {
			t.Fatal(block)
		}
		a := spans[0].Attributes
		if a["api"] != "openai-completions" || a["stop"] != "length" || a["usage.input"] != 12 ||
			a["usage.output"] != 4 || a["response.id"] != "response-1" || a["cost.total"] == nil {
			t.Fatal(a)
		}
		measurements := mem.Measurements("pi.ai.tokens")
		if len(measurements) != 4 || measurements[0].Unit != "token" ||
			len(mem.Measurements("pi.ai.first_chunk.duration")) != 1 {
			t.Fatal(measurements)
		}
		raw, err := json.Marshal([]any{spans, mem.Measurements("")})
		if err != nil || strings.Contains(string(raw), "Привет") || strings.Contains(string(raw), "private input") {
			t.Error("telemetry includes message text", err)
		}
	}
}

func TestRequestTelemetryOutcomes(t *testing.T) {
	for _, test := range []struct {
		err                error
		stop, status, name string
	}{{context.Canceled, "aborted", "ok", ""}, {errors.New("private detail"), "error", "error", "provider_error"}} {
		recorder := new(telemetry.Memory)
		ctx := telemetry.WithAdapter(t.Context(), recorder)
		client := Client{
			HTTP:     http.DefaultClient,
			Provider: "openai",
			Model:    "test",
			Token:    func(context.Context) (string, error) { return "", test.err },
		}
		_, err := client.Complete(ctx, []agent.Message{{Role: "user", Content: agent.Text("question")}}, nil, nil)
		spans := recorder.Spans()
		if err == nil || len(spans) != 1 || spans[0].Status != test.status || spans[0].ErrorName != test.name ||
			spans[0].Attributes["stop"] != test.stop || len(spans[0].Events) != 0 {
			t.Fatal(err, spans)
		}
	}
}
