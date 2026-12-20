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

const kimiClient = "17e5f671-d194-4dfb-9706-5516cb48c098"

type client struct {
	openURL                        func(string) error
	http                           *http.Client
	kimi, router, codex, anthropic string
}

func (s Store) transport() *client {
	if s.client != nil {
		return s.client
	}
	return &client{
		http: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		anthropic: "https://platform.claude.com/v1/oauth/token",
		codex:     "https://auth.openai.com",
		kimi:      "https://auth.kimi.com/api/oauth",
		router:    "https://openrouter.ai/api/v1/auth/keys",
	}
}

func (c *client) post(ctx context.Context, endpoint, contentType, body string, dst any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(dst) != nil {
		return res.StatusCode, fmt.Errorf("invalid OAuth response (HTTP %d)", res.StatusCode)
	}
	return res.StatusCode, nil
}

func SupportsLogin(provider string) bool {
	switch provider {
	case "google-ai-ultra", "anthropic", "openai-codex", "github-copilot", "kimi-coding", "openrouter":
		return true
	default:
		return false
	}
}

func (s Store) Login(ctx context.Context, provider string, out io.Writer) error {
	transport := *s.transport()
	transport.openURL = s.OpenURL
	var cred Credential
	var err error
	switch provider {
	case "google-ai-ultra":
		cred, err = transport.ultraLogin(ctx, out, s.ManualCode)
	case "openai-codex":
		cred, err = transport.codexDevice(ctx, out)
	case "github-copilot":
		cred, err = transport.copilot(ctx, out)
	case "kimi-coding":
		cred, err = transport.device(ctx, out)
	case "openrouter", "anthropic":
		cred, err = transport.pkce(ctx, provider, out, s.ManualCode)
	default:
		return errors.New("OAuth unavailable for this provider, use --api-key")
	}
	if err != nil {
		return err
	}
	return s.Save(ctx, provider, cred)
}

type token struct {
	Access   string `json:"access_token"`
	Refresh  string `json:"refresh_token"`
	Expires  int    `json:"expires_in"`
	Error    string `json:"error"`
	Interval int    `json:"interval"`
}

func (c *client) exchange(ctx context.Context, form url.Values) (Credential, token, error) {
	form.Set("client_id", kimiClient)
	return c.exchangeAt(ctx, c.kimi+"/token", form)
}

func (c *client) exchangeAt(ctx context.Context, endpoint string, form url.Values) (Credential, token, error) {
	var t token
	status, err := c.post(ctx, endpoint, "application/x-www-form-urlencoded", form.Encode(), &t)
	if err != nil {
		return Credential{}, token{}, err
	}
	if status != 200 || t.Access == "" || t.Refresh == "" || t.Expires <= 0 {
		return Credential{}, t, fmt.Errorf("provider OAuth exchange failed (HTTP %d)", status)
	}
	return Credential{
		Type:    "oauth",
		Access:  t.Access,
		Refresh: t.Refresh,
		Expires: time.Now().UnixMilli() + int64(t.Expires)*1000,
	}, t, nil
}

func (c *client) refresh(ctx context.Context, value string) (Credential, error) {
	cred, _, err := c.exchange(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {value}})
	return cred, err
}

func (c *client) device(ctx context.Context, out io.Writer) (Credential, error) {
	var d struct {
		Code     string `json:"device_code"`
		User     string `json:"user_code"`
		Link     string `json:"verification_uri_complete"`
		Expires  int    `json:"expires_in"`
		Interval int    `json:"interval"`
	}
	status, err := c.post(
		ctx,
		c.kimi+"/device_authorization",
		"application/x-www-form-urlencoded",
		"client_id="+kimiClient,
		&d,
	)
	if err != nil {
		return Credential{}, err
	}
	link, err := url.Parse(d.Link)
	if status != 200 || err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil ||
		d.Code == "" ||
		d.User == "" {
		return Credential{}, errors.New("invalid Kimi device authorization")
	}
	if err = c.showLogin(out, link.String(), d.User); err != nil {
		return Credential{}, err
	}
	if d.Interval <= 0 {
		d.Interval = 5
	}
	if d.Expires <= 0 {
		d.Expires = 900
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(d.Expires, 3600))*time.Second)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return Credential{}, ctx.Err()
		case <-time.After(time.Duration(d.Interval) * time.Second):
		}
		cred, t, err := c.exchange(
			ctx,
			url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {d.Code}},
		)
		if err == nil {
			return cred, nil
		}
		switch t.Error {
		case "authorization_pending":
		case "slow_down":
			d.Interval = max(d.Interval+5, t.Interval)
		case "access_denied", "expired_token":
			return Credential{}, errors.New("device login expired or denied")
		default:
			return Credential{}, err
		}
	}
}
