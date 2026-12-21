package mcp

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sync"
)

// AuthProvider supplies bearer tokens for one HTTP connection. Callbacks can
// run concurrently. OnUnauthorized may refresh credentials or request consent.
// It should compare the rejected token with any current token before refreshing.
type AuthProvider struct {
	Token          func(context.Context) (string, error)
	OnUnauthorized func(context.Context, UnauthorizedContext) error
}

// UnauthorizedContext identifies a rejected request. Token is sensitive and
// must not be logged. The caller owns the challenge header slice.
type UnauthorizedContext struct {
	ServerURL       string
	StatusCode      int
	WWWAuthenticate []string
	Token           string
}

type remoteAuth struct {
	provider AuthProvider
	mu       sync.Mutex
	last     string
}

func (a *remoteAuth) token(ctx context.Context, method string) (string, error) {
	if a.provider.Token == nil {
		return "", nil
	}
	if method == http.MethodDelete {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.last, nil
	}
	value, err := a.provider.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("MCP access token: %w", err)
	}
	a.mu.Lock()
	a.last = value
	a.mu.Unlock()
	return value, nil
}

var insufficientScope = regexp.MustCompile(
	`(?i)(?:^|[\s,])error\s*=\s*(?:"insufficient_scope"|insufficient_scope)(?:[\s,]|$)`,
)

func needsAuthorization(resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return true
	case http.StatusForbidden:
		for _, v := range resp.Header.Values("WWW-Authenticate") {
			if insufficientScope.MatchString(v) {
				return true
			}
		}
	}
	return false
}

// Retry only an explicit authentication challenge. A network failure can
// leave an already executed tool without a response and must never replay it.
func (r *remote) do(ctx context.Context, method string, body []byte, extra http.Header) (*http.Response, error) {
	handle := r.auth.provider.OnUnauthorized
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		token, err := r.auth.token(ctx, method)
		if err != nil {
			return nil, err
		}
		resp, err := r.sendHTTP(ctx, method, body, extra, token)
		if err != nil || attempt != 0 || handle == nil || method == http.MethodDelete || !needsAuthorization(resp) {
			return resp, err
		}
		_ = resp.Body.Close()
		challenge := UnauthorizedContext{
			ServerURL:       r.url,
			StatusCode:      resp.StatusCode,
			Token:           token,
			WWWAuthenticate: resp.Header.Clone().Values("WWW-Authenticate"),
		}
		if err := handle(ctx, challenge); err != nil {
			return nil, fmt.Errorf("MCP authorization: %w", err)
		}
	}
}
