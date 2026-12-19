package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestGoogleGenerateContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/models/test:streamGenerateContent?alt=sse" ||
			r.Header.Get("x-goog-api-key") != "example" ||
			r.Header.Get("Authorization") != "" {
			t.Error("wrong Gemini transport")
		}
		_, _ = fmt.Fprintln(w, `data: {"candidates":[{"content":{"parts":[{"text":"hello"}]}}]}`)
		_, _ = fmt.Fprintln(
			w,
			`data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"read","args":{"path":"foo"}},"thoughtSignature":"opaque"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":3,"candidatesTokenCount":4,"thoughtsTokenCount":8,"totalTokenCount":22}}`,
		)
	}))
	defer server.Close()
	c := Client{HTTP: server.Client(), Provider: "google", Model: "test", Key: "example", BaseURL: server.URL}
	m, err := c.Complete(
		t.Context(),
		[]agent.Message{{Role: "user", Content: agent.Text("prompt")}},
		nil,
		func(string) {},
	)
	if err != nil || len(m.Content) != 2 || m.Usage == nil || m.Usage.Input != 7 || m.Usage.Output != 12 ||
		m.Content[1].ID == "" {
		t.Fatal(m, err)
	}
	m.Role = "assistant"
	_, body := c.google(
		[]agent.Message{
			m,
			{Role: "toolResult", ToolCallID: m.Content[1].ID, ToolName: "read", Content: agent.Text("result")},
		},
		nil,
	)
	b, err := json.Marshal(body)
	if err != nil || !strings.Contains(string(b), "opaque") || strings.Contains(string(b), "pi_generated_") ||
		!strings.Contains(string(b), "functionResponse") {
		t.Fatal(string(b), err)
	}
	c.Model = "other"
	_, body = c.google([]agent.Message{m}, nil)
	b, err = json.Marshal(body)
	if err != nil || strings.Contains(string(b), "opaque") {
		t.Fatal("cross-model signature replay")
	}
}
