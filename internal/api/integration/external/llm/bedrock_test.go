package llm

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/aws/smithy-go/eventstream"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type awsFrame struct{ kind, body string }

func encodeFrames(t *testing.T, frames ...awsFrame) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := eventstream.NewEncoder()
	for _, f := range frames {
		var h eventstream.Headers
		if strings.HasSuffix(f.kind, "Exception") {
			h.Set(":message-type", eventstream.StringValue("exception"))
			h.Set(":exception-type", eventstream.StringValue(f.kind))
		} else {
			h.Set(":message-type", eventstream.StringValue("event"))
			h.Set(":event-type", eventstream.StringValue(f.kind))
		}
		if err := enc.Encode(&buf, eventstream.Message{Headers: h, Payload: []byte(f.body)}); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestBedrockHTTP(t *testing.T) {
	raw := encodeFrames(
		t,
		awsFrame{"messageStart", `{"role":"assistant"}`},
		awsFrame{"contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"ok"}}`},
		awsFrame{"contentBlockStart", `{"contentBlockIndex":3,"start":{"toolUse":{"toolUseId":"abc","name":"read"}}}`},
		awsFrame{"contentBlockDelta", `{"contentBlockIndex":3,"delta":{"toolUse":{"input":"{\"path\":"}}}`},
		awsFrame{"contentBlockStop", `{"contentBlockIndex":0}`},
		awsFrame{"contentBlockDelta", `{"contentBlockIndex":3,"delta":{"toolUse":{"input":"\"x\"}"}}}`},
		awsFrame{"contentBlockStop", `{"contentBlockIndex":3}`},
		awsFrame{"messageStop", `{"stopReason":"tool_use"}`},
		awsFrame{
			"metadata",
			`{"usage":{"inputTokens":3,"outputTokens":5,"cacheReadInputTokens":9,"cacheWriteInputTokens":5,"totalTokens":22,"cacheDetails":[{"ttl":"1h","inputTokens":2},{"ttl":"5m","inputTokens":3}]}}`,
		},
	)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" ||
			r.RequestURI != "/model/amazon.nova-lite-v1%3A0/converse-stream" ||
			r.Header.Get("Accept") != "application/vnd.amazon.eventstream" {
			t.Error("wrong request", r.URL)
		}
		_, _ = w.Write(raw)
	}))
	defer s.Close()
	c := Client{
		Provider: "amazon-bedrock",
		Model:    "amazon.nova-lite-v1:0",
		BaseURL:  s.URL,
		HTTP:     s.Client(),
		Key:      "test",
	}
	var events []string
	m, err := c.Stream(
		t.Context(),
		[]agent.Message{{Role: "user", Content: agent.Text("start")}},
		nil,
		func(e agent.Update) { events = append(events, e.Type) },
	)
	if err != nil || len(m.Content) != 2 || m.Content[0].Text != "ok" || m.Content[1].Name != "read" ||
		string(m.Content[1].Arguments) != `{"path":"x"}` ||
		m.StopReason != "toolUse" ||
		m.RawStopReason != "tool_use" {
		t.Fatal(m, err)
	}
	if m.Usage == nil || m.Usage.TotalTokens != 22 || m.Usage.CacheWrite1h != 2 || m.Usage.CacheRead != 9 ||
		m.Usage.Cost == nil {
		t.Fatal(m.Usage)
	}
	if strings.Join(
		events,
		" ",
	) != "text_start text_delta toolcall_start toolcall_delta text_end toolcall_delta toolcall_end" {
		t.Fatal(events)
	}
}

func TestBedrockRedactedReasoning(t *testing.T) {
	raw := encodeFrames(
		t,
		awsFrame{"messageStart", `{"role":"assistant"}`},
		awsFrame{"contentBlockDelta", `{"contentBlockIndex":2,"delta":{"reasoningContent":{"signature":"discard"}}}`},
		awsFrame{
			"contentBlockDelta",
			`{"contentBlockIndex":2,"delta":{"reasoningContent":{"redactedContent":"YQ=="}}}`,
		},
		awsFrame{
			"contentBlockDelta",
			`{"contentBlockIndex":2,"delta":{"reasoningContent":{"redactedContent":"Yg=="}}}`,
		},
		awsFrame{"contentBlockStop", `{"contentBlockIndex":2}`},
		awsFrame{
			"contentBlockDelta",
			`{"contentBlockIndex":5,"delta":{"reasoningContent":{"text":"plan","signature":"signed"}}}`,
		},
		awsFrame{"messageStop", `{"stopReason":"end_turn"}`},
	)
	b, err := (Client{}).readBedrock(iotest.OneByteReader(bytes.NewReader(raw)), func(string) {}, &agent.Message{})
	if err != nil || len(b) != 2 || !b[0].Redacted || b[0].ThinkingSignature != "YWI=" ||
		b[0].Thinking != "[Reasoning redacted]" ||
		b[1].ThinkingSignature != "signed" ||
		b[1].Thinking != "plan" {
		t.Fatal(b, err)
	}
}

func TestBedrockInvalidStreams(t *testing.T) {
	start := awsFrame{"messageStart", `{"role":"assistant"}`}
	tool := awsFrame{
		"contentBlockStart",
		`{"contentBlockIndex":0,"start":{"toolUse":{"toolUseId":"id","name":"write"}}}`,
	}
	stop := awsFrame{"messageStop", `{"stopReason":"tool_use"}`}
	corrupt := encodeFrames(t, start, stop)
	corrupt[len(corrupt)-1] ^= 1
	for _, raw := range [][]byte{
		corrupt, encodeFrames(t, start, tool), encodeFrames(t, start, tool, stop),
		encodeFrames(t, start, tool, tool, stop),
		encodeFrames(t, start, awsFrame{"contentBlockDelta", `{"contentBlockIndex":-1,"delta":{"text":"x"}}`}, stop),
		encodeFrames(t, start, awsFrame{"messageStop", `{"stopReason":"guardrail_intervened"}`}),
		encodeFrames(t, start, awsFrame{"throttlingException", `{"message":"retry later"}`}),
	} {
		b, err := (Client{}).readBedrock(bytes.NewReader(raw), func(string) {}, &agent.Message{})
		if err == nil || len(b) != 0 {
			t.Fatal(b, err)
		}
	}
}

func TestBedrockLength(t *testing.T) {
	raw := encodeFrames(
		t,
		awsFrame{"messageStart", `{"role":"assistant"}`},
		awsFrame{"messageStop", `{"stopReason":"model_context_window_exceeded"}`},
	)
	var m agent.Message
	if _, err := (Client{}).readBedrock(
		bytes.NewReader(raw),
		func(string) {},
		&m,
	); err != nil ||
		m.StopReason != "length" {
		t.Fatal(err)
	}
	if _, err := (Client{}).readBedrock(
		io.LimitReader(bytes.NewReader(raw), int64(len(raw)-2)),
		func(string) {},
		&agent.Message{},
	); err == nil {
		t.Fatal("accepted truncated frame")
	}
}
