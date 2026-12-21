package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestVertexGenerateContent(t *testing.T) {
	for _, tc := range []struct{ base, key, auth, path string }{
		{"", "test", "", "/v1/publishers/google"},
		{"/custom/v1beta1", "test", "", "/custom/v1beta1/publishers/google"},
		{"/v1/projects/proj/locations/global", "", "Bearer token", "/v1/projects/proj/locations/global/publishers/google"},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.RequestURI != tc.path+"/models/gemini-4-argon:streamGenerateContent?alt=sse" ||
				r.Header.Get("Authorization") != tc.auth ||
				r.Header.Get("x-goog-api-key") != tc.key {
				t.Error("wrong endpoint or headers", r.URL)
			}
			_, _ = fmt.Fprintln(
				w,
				`data: {"responseId":"id","modelVersion":"version","candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`,
			)
		}))
		c := Client{
			Provider: "google-vertex",
			Model:    "gemini-4-argon",
			BaseURL:  s.URL + tc.base,
			HTTP:     s.Client(),
			Key:      tc.key,
		}
		if tc.auth != "" {
			c.Token = func(context.Context) (string, error) { return "token", nil }
		}
		m, err := c.Complete(t.Context(), nil, nil, nil)
		s.Close()
		if err != nil || m.ResponseID != "id" || m.ResponseModel != "version" || m.API != vertexAPI ||
			len(m.Content) != 1 ||
			m.Content[0].Text != "ok" {
			t.Fatal(m, err)
		}
	}
}

func TestGeminiThinkingConfiguration(t *testing.T) {
	for _, tc := range []struct {
		id, level, field string
		want             any
	}{
		{"gemini-2.5-pro", "high", "thinkingBudget", 32768},
		{"gemini-2.5-flash-lite", "minimal", "thinkingBudget", 512},
		{"gemini-2.5-flash", "off", "thinkingBudget", 0},
		{"gemini-4-argon", "off", "thinkingLevel", "LOW"},
		{"gemini-3.1-flash-lite", "off", "thinkingLevel", "MINIMAL"},
		{"gemini-4-neon", "max", "thinkingLevel", "XHIGH"},
	} {
		m, _ := catalog.Lookup("google", tc.id)
		cfg := googleThinking(m, tc.id, tc.level, nil)
		if cfg[tc.field] != tc.want || tc.level == "off" && cfg["includeThoughts"] != nil {
			t.Error(tc, cfg)
		}
	}
}
