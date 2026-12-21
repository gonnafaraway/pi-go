package llm

import (
	"context"
	"net/http"
	"testing"
)

func TestAnthropicAuthHeaders(t *testing.T) {
	c := Client{Provider: "anthropic", API: "anthropic-messages", Key: "api-key"}
	req := &http.Request{Header: make(http.Header)}
	c.setHeaders(req, nil)
	if req.Header.Get("x-api-key") != "api-key" || req.Header.Get("Authorization") != "" {
		t.Error("API key header missing")
	}
	c.Token = func(context.Context) (string, error) { return "token", nil }
	if err := c.resolveCredentials(t.Context()); err != nil {
		t.Fatal(err)
	}
	req.Header = make(http.Header)
	c.setHeaders(req, nil)
	if req.Header.Get("Authorization") != "Bearer token" || req.Header.Get("x-api-key") != "" ||
		req.Header.Get("anthropic-beta") != "oauth-2025-04-20" || req.Header.Get("anthropic-version") == "" {
		t.Error("incorrect OAuth request headers")
	}
}
