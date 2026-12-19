package llm

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
)

type scriptedChat struct {
	suffix string
	reply  string
}

func (s scriptedChat) RoundTrip(req *http.Request) (*http.Response, error) {
	defer func() { _ = req.Body.Close() }()
	if req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host == "" ||
		strings.ContainsAny(req.URL.String(), "{}") || !strings.HasSuffix(req.URL.Path, s.suffix) {
		return nil, fmt.Errorf("unexpected chat endpoint %s", req.URL)
	}
	var body object
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("empty payload for %s", req.URL)
	}
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(s.reply)),
		Request:    req,
	}, nil
}

func protocolFixtures(t *testing.T) map[string]scriptedChat {
	t.Helper()
	frames := encodeFrames(t,
		awsFrame{"messageStart", `{"role":"assistant"}`},
		awsFrame{"contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"ok"}}`},
		awsFrame{"contentBlockStop", `{"contentBlockIndex":0}`},
		awsFrame{"messageStop", `{"stopReason":"end_turn"}`},
	)
	sse := func(parts ...string) string {
		var buf bytes.Buffer
		for _, part := range parts {
			_, _ = fmt.Fprintf(&buf, "data: %s\n\n", part)
		}
		return buf.String()
	}
	chat := sse(`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]")
	google := sse(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`)
	responses := sse(
		`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`,
	)
	return map[string]scriptedChat{
		"bedrock-converse-stream": {"/converse-stream", string(frames)},
		"openai-completions":      {"/chat/completions", chat},
		"mistral-conversations":   {"/v1/chat/completions", chat},
		"azure-openai-responses":  {"/responses", responses},
		"openai-responses":        {"/responses", responses},
		"openai-codex-responses":  {"/codex/responses", responses},
		"google-generative-ai":    {":streamGenerateContent", google},
		"google-vertex":           {":streamGenerateContent", google},
		"google-interactions": {"/interactions:createPerUserQuota", sse(
			`{"event_type":"step.start","index":0,"step":{"type":"model_output"}}`,
			`{"event_type":"step.delta","index":0,"delta":{"type":"text","text":"ok"}}`,
			`{"event_type":"step.stop","index":0}`,
			`{"event_type":"interaction.completed","interaction":{"status":"completed"}}`)},
		"anthropic-messages": {"/messages", sse(
			`{"type":"content_block_start","content_block":{"type":"text"}}`,
			`{"type":"content_block_delta","delta":{"text":"ok"}}`,
			`{"type":"content_block_stop"}`,
			`{"type":"message_stop"}`)},
		"pi-messages": {"/messages", sse(
			`{"type":"text_start","contentIndex":0}`,
			`{"type":"text_delta","contentIndex":0,"delta":"ok"}`,
			`{"type":"text_end","contentIndex":0,"content":"ok"}`,
			`{"type":"done","reason":"stop"}`)},
	}
}

// TestCatalogChatRoundTrips goes through request serialization, an in-memory
// RoundTripper and stream decoding. No network or provider account is used.
func TestCatalogChatRoundTrips(t *testing.T) {
	t.Setenv("AZURE_OPENAI_BASE_URL", "https://demo.openai.azure.com")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "demo")
	t.Setenv("CLOUDFLARE_GATEWAY_ID", "gateway")
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AZURE_OPENAI_DEPLOYMENT_NAME_MAP", "")
	t.Setenv("AZURE_OPENAI_API_VERSION", "v1")
	fixtures := protocolFixtures(t)
	models, err := catalog.Search("chat", "")
	if err != nil {
		t.Fatal(err)
	}
	var registry env.Registry
	providers := map[string]bool{}
	checked := map[string]int{}
	history := []agent.Message{{Role: "user", Content: agent.Text("ping")}}
	for _, model := range models {
		fixture, ok := fixtures[model.API]
		if !ok {
			t.Fatalf("missing fixture for %s", model.API)
		}
		key := "test"
		if model.API == codexAPI {
			key = "test." + base64.RawURLEncoding.EncodeToString(
				[]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"example"}}`),
			) + ".fixture"
		}
		e, err := registry.Resolve(model.Provider, model.ID, key)
		if err != nil {
			t.Fatal(model.ID, err)
		}
		client := Client{
			Provider:     model.Provider,
			Model:        model.ID,
			API:          e.API,
			BaseURL:      e.URL,
			Key:          e.Key,
			HTTP:         &http.Client{Transport: fixture},
			DisableRetry: true,
		}
		m, err := client.Complete(t.Context(), history, nil, nil)
		if err != nil || m.API != model.API || m.Model != model.ID || len(m.Content) != 1 || m.Content[0].Text != "ok" {
			t.Fatalf("%s/%s (%s): %v, %v", model.Provider, model.ID, model.API, m, err)
		}
		providers[model.Provider] = true
		checked[model.API]++
	}
	if len(checked) != len(fixtures) {
		t.Fatalf("protocol count mismatch: %v", checked)
	}
	t.Logf("%d chat models, %d providers, %d protocols: %v", len(models), len(providers), len(checked), checked)
}
