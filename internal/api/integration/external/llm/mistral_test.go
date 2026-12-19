package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestMistralToolIDs(t *testing.T) {
	ids := mistralIDs{}
	// Reference values from Pi's TypeScript shortHash, including a UTF-16 pair.
	for _, tc := range []struct{ id, want string }{
		{"abc123456", "abc123456"},
		{"abc-123456", "1chtyhv15"},
		{"abc-123456", "1chtyhv15"},
		{"bad:abc", "1qevexe1v"},
		{"🤖", "19ogyn5h9"},
		{"toolcall:0", "toolcall0"},
		{"toolcall:10", "3o69b1b2x"},
	} {
		if got := ids.normalize(tc.id); got != tc.want {
			t.Errorf("%q => %q, want %q", tc.id, got, tc.want)
		}
	}
}

func TestMistralHTTP(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" ||
			r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("x-affinity") != "session-1" {
			t.Error("wrong route or headers", r.URL)
		}
		var body struct {
			CacheKey  string `json:"prompt_cache_key"`
			Effort    string `json:"reasoning_effort"`
			MaxTokens int    `json:"max_tokens"`
			Messages  []struct {
				Role    string
				Content json.RawMessage
				CallID  string                `json:"tool_call_id"`
				Calls   []struct{ ID string } `json:"tool_calls"`
			}
			Tools []struct{ Function struct{ Strict *bool } }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.CacheKey != "session-1" || body.Effort != "high" || body.MaxTokens != 123 || len(body.Tools) != 1 ||
			body.Tools[0].Function.Strict == nil || *body.Tools[0].Function.Strict {
			t.Error(body)
		}
		if len(body.Messages) != 4 || len(body.Messages[2].Calls) != 1 || body.Messages[2].Calls[0].ID != "1qevexe1v" ||
			body.Messages[3].CallID != "1qevexe1v" || !strings.Contains(string(body.Messages[2].Content), "thinking") ||
			!strings.Contains(string(body.Messages[3].Content), "[tool error] failed") {
			t.Error(body.Messages)
		}
		_, _ = io.WriteString(
			w,
			"data: "+`{"id":"answer","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n",
		)
	}))
	defer s.Close()
	c := Client{
		Provider:  "mistral",
		Model:     "mistral-medium-latest",
		BaseURL:   s.URL,
		Key:       "test",
		HTTP:      s.Client(),
		Thinking:  "medium",
		SessionID: "session-1",
		System:    "system",
		Mistral:   MistralOptions{MaxTokens: 123},
	}
	h := []agent.Message{
		{Role: "user", Content: agent.Text("start")},
		{
			Role:     "assistant",
			Provider: c.Provider,
			Model:    c.Model,
			API:      mistralAPI,
			Content: []agent.Block{
				{Type: "thinking", Thinking: "plan"},
				{Type: "toolCall", ID: "bad:abc", Name: "lookup", Arguments: json.RawMessage("{}")},
			},
		},
		{Role: "toolResult", ToolCallID: "bad:abc", ToolName: "lookup", IsError: true, Content: agent.Text("failed")},
	}
	m, err := c.Complete(t.Context(), h, []agent.Tool{{Name: "lookup", Parameters: object{"type": "object"}}}, nil)
	if err != nil || m.API != mistralAPI || m.ResponseID != "answer" || m.StopReason != "stop" ||
		m.RawStopReason != "stop" ||
		m.Content[0].Text != "ok" {
		t.Fatal(m, err)
	}
}

func TestMistralStream(t *testing.T) {
	raw := `data: {"id":"response-1","choices":[{"delta":{"content":[{"type":"thinking","thinking":[{"type":"text","text":"reason"}]}]}}]}

data: {"id":"later","choices":[{"delta":{"content":[{"type":"text","text":"от"},"вет",""]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"id":"abc123456","index":0,"function":{"name":"lookup","arguments":"{\"query\":"}}]}}]}

data: {"choices":[{"finish_reason":"tool_calls","delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"pi\"}"}}]}}]}

data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"prompt_tokens_details":{"cached_tokens":3},"total_tokens":14}}

data: [DONE]

`
	var events []string
	c := Client{
		updates: &updates{
			indices: map[streamKey]int{},
			closed:  map[int]bool{},
			emit:    func(e agent.Update) { events = append(events, e.Type) },
		},
	}
	var text strings.Builder
	var m agent.Message
	blocks, err := c.readMistral(
		iotest.OneByteReader(strings.NewReader(strings.ReplaceAll(raw, "\n", "\r\n"))),
		func(s string) { text.WriteString(s) },
		&m,
	)
	if err != nil || len(blocks) != 3 || blocks[0].Thinking != "reason" || blocks[1].Text != "ответ" ||
		text.String() != "ответ" ||
		blocks[2].ID != "abc123456" ||
		string(blocks[2].Arguments) != `{"query":"pi"}` {
		t.Fatal(blocks, err)
	}
	m.Content = blocks
	c.updates.finish(m)
	if m.StopReason != "toolUse" || m.RawStopReason != "tool_calls" || m.ResponseID != "response-1" || m.Usage == nil ||
		m.Usage.Input != 7 ||
		m.Usage.Output != 4 ||
		m.Usage.CacheRead != 3 ||
		m.Usage.TotalTokens != 14 {
		t.Fatal(m)
	}
	want := "thinking_start thinking_delta thinking_end text_start text_delta text_delta text_end toolcall_start toolcall_delta toolcall_delta toolcall_end"
	if strings.Join(events, " ") != want {
		t.Fatal(events)
	}
}

func TestMistralMissingCallID(t *testing.T) {
	raw := `data: {"choices":[{"delta":{"tool_calls":[{"id":"null","index":0,"function":{"name":"lookup","arguments":{"q":"pi"}}}]},"finish_reason":"tool_calls"}]}`
	blocks, err := (Client{}).readMistral(strings.NewReader(raw), func(string) {}, &agent.Message{})
	if err != nil || len(blocks) != 1 || blocks[0].ID != "toolcall0" || string(blocks[0].Arguments) != `{"q":"pi"}` {
		t.Fatal(blocks, err)
	}
}

func TestMistralTerminalEvents(t *testing.T) {
	for _, tc := range []struct {
		reason, want string
		bad          bool
	}{
		{"model_length", "length", false}, {"length", "length", false}, {"stop", "stop", false}, {"unknown", "error", true}, {"error", "error", true}, {"", "", true},
	} {
		var m agent.Message
		sse := fmt.Sprintf(`data: {"choices":[{"finish_reason":%q,"delta":{"content":""}}]}`, tc.reason)
		blocks, err := (Client{}).readMistral(strings.NewReader(sse), func(string) {}, &m)
		if (err != nil) != tc.bad || len(blocks) != 0 || m.RawStopReason != tc.reason || m.StopReason != tc.want {
			t.Fatal(tc, m, err)
		}
	}
	for _, sse := range []string{"data: [DONE]", "data: null", "data: {}", `data: {"choices":[{"delta":{"content":"incomplete"}}]}`, `data: {"choices":[{"finish_reason":"tool_calls","delta":{"tool_calls":[{"function":{"name":"read","arguments":"{"}}]}}]}`} {
		if _, err := (Client{}).readMistral(strings.NewReader(sse), func(string) {}, &agent.Message{}); err == nil {
			t.Error("accepted", sse)
		}
	}
}

func TestMistralOptionsAndOmittedImage(t *testing.T) {
	c := Client{SessionID: "session", Mistral: MistralOptions{CacheRetention: "none"}, Thinking: "high"}
	h := []agent.Message{{Role: "user", Content: []agent.Block{{Type: "image", MIMEType: "image/png", Data: "abcd"}}}}
	_, body := c.mistral(h, nil, catalog.Model{Reasoning: true})
	if body["prompt_cache_key"] != nil || body["prompt_mode"] != "reasoning" ||
		body["messages"].([]object)[0]["content"] != "(image omitted: model does not support images)" {
		t.Fatal(body)
	}
	meta, _ := catalog.Lookup("mistral", "mistral-small-latest")
	c.Thinking = "off"
	_, body = c.mistral(nil, nil, meta)
	if body["reasoning_effort"] != "none" || body["prompt_mode"] != nil {
		t.Fatal(body)
	}
}
