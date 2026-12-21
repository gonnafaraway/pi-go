package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func (c *client) routerToken(ctx context.Context, code, verifier string) (Credential, error) {
	body, err := json.Marshal(map[string]string{
		"code": code, "code_verifier": verifier, "code_challenge_method": "S256",
	})
	if err != nil {
		return Credential{}, err
	}
	var result struct{ Key string }
	status, err := c.post(ctx, c.router, "application/json", string(body), &result)
	if err != nil {
		return Credential{}, err
	}
	if status != http.StatusOK || result.Key == "" {
		return Credential{}, fmt.Errorf("OpenRouter exchange failed (HTTP %d)", status)
	}
	return Credential{Type: "oauth", Access: result.Key, Expires: 9007199254740991}, nil
}

func (c *client) anthropicToken(ctx context.Context, request map[string]string) (Credential, error) {
	request["client_id"] = anthropicClient
	body, err := json.Marshal(request)
	if err != nil {
		return Credential{}, err
	}
	var result token
	status, err := c.post(ctx, c.anthropic, "application/json", string(body), &result)
	if err != nil {
		return Credential{}, err
	}
	if status != http.StatusOK || result.Access == "" || result.Refresh == "" || result.Expires <= 0 {
		return Credential{}, fmt.Errorf("anthropic exchange failed (HTTP %d)", status)
	}
	lifetime := time.Duration(result.Expires) * time.Second
	margin := min(5*time.Minute, lifetime/4)
	return Credential{
		Type: "oauth", Access: result.Access, Refresh: result.Refresh,
		Expires: time.Now().Add(lifetime - margin).UnixMilli(),
	}, nil
}
