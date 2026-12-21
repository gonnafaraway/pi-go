package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func xaiCredential(t token, previous string) (Credential, error) {
	if t.Refresh == "" {
		t.Refresh = previous
	}
	if t.Access == "" || t.Refresh == "" || t.Expires <= 0 || int64(t.Expires) > int64((1<<63-1)/time.Second) {
		return Credential{}, errors.New("invalid token response from xAI")
	}
	expiry := time.Now().Add(time.Duration(t.Expires)*time.Second - 5*time.Minute)
	return Credential{Type: "oauth", Access: t.Access, Refresh: t.Refresh, Expires: expiry.UnixMilli()}, nil
}

func (c *client) refreshXAI(ctx context.Context, refresh string) (Credential, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {xaiClientID}}
	t := token{Expires: 3600}
	status, err := c.post(ctx, xaiTokenURL, deviceForm, form.Encode(), &t)
	if err != nil {
		return Credential{}, err
	}
	if status < 200 || status >= 300 || t.Error != "" {
		return Credential{}, fmt.Errorf("token refresh for xAI failed (HTTP %d)", status)
	}
	return xaiCredential(t, refresh)
}

// Meta exchanges the identity token for a separate, short-lived inference
// key. Only the latter is passed to the model API.
func (c *client) metaKey(ctx context.Context, identity string) (Credential, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://api.meta.ai/muse-code/key",
		strings.NewReader("{}"),
	)
	if err != nil {
		return Credential{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+identity)
	req.Header.Set("X-Api-Version", "1.0.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return Credential{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return Credential{}, errors.New("expired Meta session, sign in again")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Credential{}, fmt.Errorf("key request for Meta failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Key string `json:"api_key"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || result.Key == "" {
		return Credential{}, errors.New("missing Meta inference key, check account setup")
	}
	return Credential{
		Type:    "oauth",
		Refresh: identity,
		Access:  result.Key,
		Expires: time.Now().Add(24 * time.Hour).UnixMilli(),
	}, nil
}
