package llm

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestCodexSSE(t *testing.T) {
	claim := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"example"}}`),
	)
	token := "test." + claim + ".fixture"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/codex/responses" || r.Header.Get("Authorization") != "Bearer "+token ||
			r.Header.Get(
				"chatgpt-account-id",
			) != "example" || r.Header.Get("session-id") != "sid" || r.Header.Get("OpenAI-Beta") != "responses=experimental" {
			t.Error("wrong request")
		}
		var body struct {
			Instructions *string
			Input        []struct{ Role string }
			Reasoning    struct{ Effort string }
			Cache        string `json:"prompt_cache_key"`
			Parallel     bool   `json:"parallel_tool_calls"`
		}
		if err := json.NewDecoder(r.Body).
			Decode(&body); err != nil || body.Instructions != nil || len(body.Input) != 2 || body.Input[0].Role != "developer" || body.Reasoning.Effort != "low" || body.Cache != "sid" ||
			!body.Parallel {
			t.Error(body, err)
		}
		_, _ = io.WriteString(w, `data: {"type":"response.output_text.delta","output_index":0,"delta":"ok"}

data: {"type":"response.done","response":{"status":"completed","id":"r","model":"test","usage":{"input_tokens":3,"output_tokens":2}}}

`)
	}))
	defer s.Close()
	c := Client{
		Provider:  "openai-codex",
		Model:     "gpt-6.2-sol",
		BaseURL:   s.URL,
		HTTP:      s.Client(),
		Key:       token,
		SessionID: "sid",
		System:    "sys",
		Thinking:  "minimal",
	}
	for _, suffix := range []string{"", "/codex", "/codex/responses/"} {
		c.BaseURL = s.URL + suffix
		m, err := c.Complete(t.Context(), []agent.Message{{Role: "user", Content: agent.Text("start")}}, nil, nil)
		if err != nil || m.API != codexAPI || m.ResponseID != "r" || m.ResponseModel != "test" || len(m.Content) != 1 ||
			m.Content[0].Text != "ok" ||
			m.Usage.TotalTokens != 5 {
			t.Fatal(m, err)
		}
	}
	for _, bad := range []string{"", "not-a-token", "test.e30.test"} {
		c.Key = bad
		if _, err := c.Complete(t.Context(), nil, nil, nil); err == nil {
			t.Error("accepted invalid token")
		}
	}
}

func TestGoogleInteractions(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/interactions:createPerUserQuota" || r.Header.Get("Authorization") != "Bearer demo" ||
			r.Header.Get("x-goog-api-key") != "" {
			t.Error("wrong transport")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(raw), `"thinking_level":"low"`) ||
			!strings.Contains(string(raw), `"type":"user_input"`) {
			t.Error(string(raw), err)
		}
		for _, event := range []string{
			`{"event_type":"step.start","index":1,"step":{"type":"thought","signature":"a"}}`,
			`{"event_type":"step.delta","index":1,"delta":{"type":"thought_summary","content":{"type":"text","text":"plan"}}}`,
			`{"event_type":"step.delta","index":1,"delta":{"type":"thought_signature","signature":"b"}}`,
			`{"event_type":"step.stop","index":1}`,
			`{"event_type":"step.start","index":3,"step":{"type":"model_output"}}`,
			`{"event_type":"step.delta","index":3,"delta":{"type":"text","text":"ok"}}`,
			`{"event_type":"step.stop","index":3}`,
			`{"event_type":"step.start","index":7,"step":{"type":"function_call","id":"id","name":"read"}}`,
			`{"event_type":"step.delta","index":7,"delta":{"type":"arguments_delta","arguments":"{\"path\":"}}`,
			`{"event_type":"step.delta","index":7,"delta":{"type":"arguments_delta","arguments":"\"x\"}"}}`,
			`{"event_type":"step.stop","index":7}`,
			`{"event_type":"interaction.completed","interaction":{"id":"r","status":"requires_action","usage":{"total_input_tokens":9,"total_cached_tokens":1,"total_output_tokens":4,"total_thought_tokens":2,"total_tokens":15}}}`,
			"[DONE]",
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", event)
		}
	}))
	defer s.Close()
	c := Client{Provider: "google-ai-ultra", Model: "gemini-4-neon", HTTP: s.Client(), BaseURL: s.URL, Key: "demo"}
	h := []agent.Message{{Role: "user", Content: agent.Text("hello")}}
	var text strings.Builder
	m, err := c.Complete(t.Context(), h, nil, func(s string) { text.WriteString(s) })
	if err != nil || m.StopReason != "toolUse" || m.ResponseID != "r" || text.String() != "ok" || len(m.Content) != 3 ||
		m.Content[0].Thinking != "plan" || m.Content[0].ThinkingSignature != "ab" || string(m.Content[2].Arguments) != `{"path":"x"}` {
		t.Fatal(m, err)
	}
	if m.Usage == nil || m.Usage.Input != 8 || m.Usage.Output != 6 || m.Usage.Reasoning != 2 ||
		m.Usage.TotalTokens != 15 {
		t.Fatal(m.Usage)
	}
	m.Role = "assistant"
	steps := c.assistantSteps(nil, m)
	if len(steps) != 3 || steps[0]["signature"] != "ab" || steps[2]["id"] != "id" {
		t.Fatal(steps)
	}
	m.Model = "other"
	steps = c.assistantSteps(nil, m)
	if len(steps) != 3 || steps[0]["type"] != "model_output" ||
		steps[1]["signature"] != "skip_thought_signature_validator" {
		t.Fatal(steps)
	}
}

func TestInteractionRejectsInterruptedTool(t *testing.T) {
	start := `data: {"event_type":"step.start","index":1,"step":{"type":"function_call","id":"id","name":"edit"}}` + "\n\n"
	for _, end := range []string{
		"[DONE]",
		`{"event_type":"interaction.completed","interaction":{"status":"requires_action"}}`,
		`{"event_type":"interaction.completed","interaction":{"status":"failed"}}`,
		`{"event_type":"error","error":{"message":"invalid"}}`,
	} {
		r := strings.NewReader(start + "data: " + end + "\n\n")
		if b, err := (Client{}).readInteractions(r, func(string) {}, &agent.Message{}); err == nil || len(b) != 0 {
			t.Fatal(b, err)
		}
	}
}
