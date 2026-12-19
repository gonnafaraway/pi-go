package llm

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGatewayHeaders(t *testing.T) {
	for _, api := range []string{"anthropic-messages", "openai-completions", "openai-responses"} {
		c := Client{Provider: "cloudflare-ai-gateway", API: api, Key: "test"}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		c.setHeaders(r, nil)
		if r.Header.Get("cf-aig-authorization") != "Bearer test" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("x-api-key") != "" {
			t.Fatal(api)
		}
	}
	for provider, header := range map[string]string{"opencode": "x-opencode-session", "opencode-go": "x-opencode-session", "openrouter": "x-session-id"} {
		c := Client{Provider: provider, SessionID: "thread"}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		c.setHeaders(r, nil)
		if r.Header.Get(header) != "thread" {
			t.Fatal(provider)
		}
		c.Headers = map[string]string{header: "caller"}
		c.setHeaders(r, nil)
		if r.Header.Get(header) != "caller" {
			t.Fatal(provider)
		}
	}
}
