package llm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/telemetry"
)

func TestLiveToolUpdates(t *testing.T) {
	received := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(
			w,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":"{\"path\":"}}]}}]}`,
		)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
			return
		}
		select {
		case <-received:
		case <-time.After(5 * time.Second):
			t.Error("tool delta was buffered")
			return
		}
		_, _ = fmt.Fprintln(
			w,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a\"}"}}]}}]}`,
		)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), Provider: "openai", BaseURL: server.URL, Model: "test"}
	var events []agent.Update
	recorder := new(telemetry.Memory)
	m, err := client.Stream(
		telemetry.WithAdapter(t.Context(), recorder),
		[]agent.Message{{Role: "user", Content: agent.Text("demo")}},
		nil,
		func(e agent.Update) {
			events = append(events, e)
			if e.Type == "toolcall_delta" && e.Delta == `{"path":` {
				if len(recorder.Measurements("pi.ai.first_chunk.duration")) != 1 {
					t.Error("first chunk timing missing on live call")
				}
				close(received)
			}
		},
	)
	if err != nil || len(events) != 4 || len(m.Content) != 1 {
		t.Fatal(err, events, m)
	}
	if events[0].Type != "toolcall_start" || events[3].Type != "toolcall_end" || events[3].ToolCall == nil ||
		events[3].ToolCall.Name != "read" {
		t.Fatal(events)
	}
	if string(events[0].Partial.Content[0].Arguments) != "{}" ||
		string(events[2].Partial.Content[0].Arguments) != `{"path":"a"}` {
		t.Fatal("invalid snapshot")
	}
	spans := recorder.Spans()
	if len(spans) != 1 || len(spans[0].Events) != 2 {
		t.Fatal(spans)
	}
	attrs := spans[0].Events[1].Attributes
	if attrs["type"] != "tool_call" || attrs["tool"] != "read" || attrs["chars"] != 12 {
		t.Fatal(attrs)
	}
}

func TestAnthropicTypedUpdates(t *testing.T) {
	raw := `data: {"type":"content_block_start","content_block":{"type":"thinking"}}
data: {"type":"content_block_delta","delta":{"thinking":"reason"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"text"}}
data: {"type":"content_block_delta","delta":{"text":"answer"}}
data: {"type":"content_block_stop"}
data: {"type":"message_stop"}`
	var events []string
	u := &updates{
		indices: map[streamKey]int{},
		closed:  map[int]bool{},
		emit:    func(e agent.Update) { events = append(events, e.Type) },
	}
	var plain strings.Builder
	blocks, err := anthropicStream(strings.NewReader(raw), func(s string) { plain.WriteString(s) }, &agent.Message{}, u)
	if err != nil {
		t.Fatal(err)
	}
	u.finish(agent.Message{Content: blocks})
	if plain.String() != "answer" ||
		strings.Join(events, ",") != "thinking_start,thinking_delta,thinking_end,text_start,text_delta,text_end" {
		t.Fatal(events, plain.String())
	}
}
