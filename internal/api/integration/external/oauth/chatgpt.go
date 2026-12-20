package oauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

const (
	chatGPTRedirect = "http://127.0.0.1:1455/auth/callback"
	chatGPTResource = "https://api.openai.com/v1"
	directScope     = "chatgpt.tokens.use.direct"
)

type chatGPTGrant struct {
	code, clientID string
}

// ChatGPT registers a new public client on each sign-in. Only the ID
// issued in the callback can be used to exchange and refresh that grant.
func (c *client) chatGPT(
	parent context.Context,
	out io.Writer,
	deviceID string,
	manual func() (string, error),
) (Credential, error) {
	id, err := uuid.Parse(deviceID)
	if err != nil || !strings.EqualFold(id.String(), deviceID) {
		return Credential{}, errors.New("ChatGPT sign-in requires a device UUID")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	redirect, err := url.Parse(chatGPTRedirect)
	if err != nil {
		return Credential{}, err
	}
	var ln net.Listener
	if manual == nil {
		ln, err = net.Listen("tcp4", redirect.Host)
		if err != nil {
			return Credential{}, fmt.Errorf("open ChatGPT callback on port 1455: %w", err)
		}
		defer func() { _ = ln.Close() }()
	}
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	query := url.Values{
		"client_id":             {"dynamic_agent_client"},
		"agent_name_hint":       {"pi-go"},
		"ext_agent_host_id":     {id.URN()},
		"response_type":         {"code"},
		"redirect_uri":          {chatGPTRedirect},
		"resource":              {chatGPTResource},
		"scope":                 {"openid profile email offline_access resource.invoke " + directScope},
		"state":                 {state},
		"code_challenge":        {oauth2.S256ChallengeFromVerifier(verifier)},
		"code_challenge_method": {"S256"},
		"nonce":                 {oauth2.GenerateVerifier()},
	}
	if err := c.showLogin(out, c.codex+"/api/accounts/authorize?"+query.Encode(), ""); err != nil {
		return Credential{}, err
	}
	grant, err := chatGPTCallback(ctx, ln, *redirect, state, manual)
	if err != nil {
		return Credential{}, err
	}
	return c.chatGPTToken(ctx, grant.clientID, url.Values{
		"grant_type": {
			"authorization_code",
		},
		"code":          {grant.code},
		"code_verifier": {verifier},
		"redirect_uri":  {chatGPTRedirect},
	})
}

func chatGPTCallback(
	ctx context.Context,
	ln net.Listener,
	redirect url.URL,
	state string,
	manual func() (string, error),
) (chatGPTGrant, error) {
	parse := func(raw string) (chatGPTGrant, error) {
		values, err := url.ParseQuery(raw)
		if err != nil || values.Has("error") || len(values["state"]) != 1 || values.Get("state") != state ||
			len(values["code"]) != 1 || len(values["client_id"]) != 1 {
			return chatGPTGrant{}, errors.New("invalid ChatGPT response or state")
		}
		code, clientID := strings.TrimSpace(values.Get("code")), strings.TrimSpace(values.Get("client_id"))
		if code == "" || clientID == "" {
			return chatGPTGrant{}, errors.New("missing ChatGPT code or issued client ID")
		}
		return chatGPTGrant{code: code, clientID: clientID}, nil
	}
	if manual == nil {
		return receiveCallback(ctx, ln, redirect, parse)
	}
	input, err := manual()
	if err != nil {
		return chatGPTGrant{}, err
	}
	u, err := url.Parse(strings.TrimSpace(input))
	if err != nil || u.User != nil || u.Scheme != redirect.Scheme || u.Host != redirect.Host ||
		u.EscapedPath() != redirect.EscapedPath() || u.Fragment != "" {
		return chatGPTGrant{}, errors.New("paste the complete ChatGPT loopback redirect URL")
	}
	return parse(u.RawQuery)
}

func (c *client) chatGPTToken(ctx context.Context, clientID string, form url.Values) (Credential, error) {
	if strings.TrimSpace(clientID) == "" {
		return Credential{}, errors.New("missing client ID, reconnect ChatGPT")
	}
	form.Set("client_id", clientID)
	form.Set("resource", chatGPTResource)
	var result struct {
		token
		IDToken string `json:"id_token"`
	}
	status, err := c.post(
		ctx,
		c.codex+"/api/accounts/oauth/token",
		"application/x-www-form-urlencoded",
		form.Encode(),
		&result,
	)
	if err != nil {
		return Credential{}, err
	}
	scopes := strings.Fields(result.Scope)
	if status != http.StatusOK || strings.TrimSpace(result.Access) == "" || strings.TrimSpace(result.Refresh) == "" ||
		result.Expires <= 0 || int64(result.Expires) > 1<<52 || !slices.Contains(scopes, directScope) ||
		form.Get("grant_type") == "authorization_code" && strings.TrimSpace(result.IDToken) == "" {
		return Credential{}, fmt.Errorf("invalid ChatGPT subscription grant (HTTP %d)", status)
	}
	return Credential{
		Type: "oauth", ClientID: clientID, Scopes: scopes, Access: result.Access, Refresh: result.Refresh,
		Expires: time.Now().Add(-3*time.Minute).UnixMilli() + int64(result.Expires)*1000,
	}, nil
}
