package llm

import (
	"encoding/json"
	"errors"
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

func TestPiMessages(t *testing.T) {
	events := []string{
		`{"type":"start"}`,
		`{"type":"thinking_start","contentIndex":0}`,
		`{"type":"thinking_delta","contentIndex":0,"delta":"plan"}`,
		`{"type":"thinking_end","contentIndex":0,"content":"plan","contentSignature":"sig"}`,
		`{"type":"text_start","contentIndex":1}`,
		`{"type":"text_delta","contentIndex":1,"delta":"Hello"}`,
		`{"type":"text_end","contentIndex":1,"content":"Hello"}`,
		`{"type":"toolcall_start","contentIndex":2,"id":"call_1","toolName":"read"}`,
		`{"type":"toolcall_delta","contentIndex":2,"delta":"{\"path\":"}`,
		`{"type":"toolcall_delta","contentIndex":2,"delta":"\"a.txt\"}"}`,
		`{"type":"toolcall_end","contentIndex":2,"toolCall":{"type":"toolCall","id":"call_1","name":"read","arguments":{"path":"a.txt"}}}`,
		`{"type":"done","reason":"toolUse","responseId":"r1","responseModel":"upstream","providerThinkingLevel":"high","usage":{"input":10,"output":5,"cost":{"total":0.3}}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/v1/messages?debug=1" || r.Header.Get("Authorization") != "Bearer test" ||
			r.Header.Get("Accept") != "text/event-stream" {
			t.Error("wrong request")
		}
		var body struct {
			Model   string
			Context struct {
				Messages []struct {
					Role, Content string
					ToolsAdded    []agent.Tool
				}
			}
			Options PiMessagesOptions
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		msgs := body.Context.Messages
		if len(msgs) != 2 || msgs[0].Role != "system" || len(msgs[0].ToolsAdded) != 1 || msgs[1].Content != "hello" ||
			body.Options.SessionID != "s" ||
			body.Options.MaxTokens != 100 {
			t.Error(body)
		}
		for _, event := range events {
			_, _ = fmt.Fprintf(w, "data: %s\r\n\r\n", event)
		}
	}))
	defer srv.Close()
	c := Client{
		HTTP:      srv.Client(),
		BaseURL:   srv.URL + "/v1",
		Key:       "test",
		Model:     "deepseek-v4.1-flash",
		Provider:  "radius",
		System:    "system",
		PiOptions: PiMessagesOptions{SessionID: "s", Debug: true, MaxTokens: 100},
	}
	var updates []agent.Update
	m, err := c.Stream(
		t.Context(),
		[]agent.Message{{Role: "user", Content: agent.Text("hello")}},
		[]agent.Tool{{Name: "read"}},
		func(u agent.Update) { updates = append(updates, u) },
	)
	if err != nil || len(m.Content) != 3 || m.Content[0].ThinkingSignature != "sig" || m.Content[1].Text != "Hello" ||
		string(m.Content[2].Arguments) != `{"path":"a.txt"}` {
		t.Fatal(m, err)
	}
	if len(updates) != 10 || updates[9].Type != "toolcall_end" || updates[9].ToolCall.ID != "call_1" ||
		updates[0].Partial.StopReason != "pending" {
		t.Fatal(updates)
	}
	if m.Usage.TotalTokens != 15 || m.Usage.Cost.Total != 0.3 || m.ResponseID != "r1" ||
		m.ResponseModel != "upstream" ||
		m.ProviderThinkingLevel != "high" {
		t.Fatal(m)
	}
}

func TestPiMessageFailures(t *testing.T) {
	for _, raw := range []string{
		`{"type":"text_start","contentIndex":1000000000}`,
		`{"type":"text_start","contentIndex":-1}`,
		`{"type":"text_delta","contentIndex":0}`,
		`{"type":"text_start","contentIndex":0}`,
		`{"type":"toolcall_start","contentIndex":0,"id":"a","toolName":"read"}

data: {"type":"done","reason":"toolUse"}`,
		`{"type":"toolcall_start","contentIndex":0,"id":"a","toolName":"read"}

data: {"type":"toolcall_end","contentIndex":0,"toolCall":{"type":"toolCall","name":"write","id":"a","arguments":{}}}`,
		`{"type":"error","reason":"error","errorMessage":"refused","usage":{"input":8}}`,
	} {
		var m agent.Message
		blocks, err := (Client{}).readPiMessages(strings.NewReader("data: "+raw), func(string) {}, &m, catalog.Model{})
		if err == nil || len(blocks) > 0 {
			t.Fatal(raw, blocks)
		}
		if strings.Contains(raw, "refused") && (m.Usage == nil || m.Usage.Input != 8) {
			t.Fatal(m)
		}
	}
}

func TestSSESplitFrames(t *testing.T) {
	for _, sep := range []string{"\r", "\n", "\r\n"} {
		input := strings.Join(
			[]string{
				": ping",
				"event: message",
				"data: {",
				"data: \"value\":\"привет\"}",
				"",
				"data: null",
				"",
				"data: [DONE]",
				"",
				"data: end",
			},
			sep,
		)
		var events []string
		err := readEvents(iotest.OneByteReader(strings.NewReader(input)), func(b []byte) error {
			if string(b) == "end" {
				return io.EOF
			}
			events = append(events, string(b))
			return nil
		})
		if err != nil || len(events) != 2 || events[0] != "{\n\"value\":\"привет\"}" {
			t.Fatal(events, err)
		}
	}
	if err := readEvents(
		strings.NewReader("data: [DONE]\n\n"),
		func([]byte) error { return nil },
	); !errors.Is(
		err,
		io.ErrUnexpectedEOF,
	) {
		t.Fatal(err)
	}
}
