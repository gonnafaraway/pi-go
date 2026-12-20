package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

type oauthSettings struct {
	ClientID, ClientName, ClientSecret string
	ClientRegistration, Scope          string
	CallbackPort                       int
	CallbackURL, AuthServerMetadataURL string
}

type oauthClient struct {
	ID        string   `json:"client_id"`
	Secret    string   `json:"client_secret,omitempty"`
	Method    string   `json:"token_endpoint_auth_method,omitempty"`
	Redirects []string `json:"redirect_uris,omitempty"`
}

type oauthTokens struct {
	Access   string `json:"access_token"`
	Type     string `json:"token_type"`
	Refresh  string `json:"refresh_token,omitempty"`
	Lifetime *int64 `json:"expires_in,omitempty"`
	Scope    string `json:"scope,omitempty"`
	IDToken  string `json:"id_token,omitempty"`
}

type oauthState struct {
	ServerURL string         `json:"serverUrl"`
	Client    *oauthClient   `json:"clientInformation,omitempty"`
	Tokens    oauthTokens    `json:"tokens"`
	Expires   int64          `json:"tokensExpireAt,omitempty"`
	Discovery discoveryState `json:"discovery"`
}

type account struct {
	path, key, name, server string
	settings                oauthSettings
}

func (c config) canSignIn() bool {
	if c.URL == "" || c.Command != "" {
		return false
	}
	for k := range c.Headers {
		if strings.EqualFold(k, "Authorization") {
			return false
		}
	}
	return true
}

func newAccount(dir, name string, c config) (account, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return account{}, errors.New("invalid MCP URL")
	}
	u.Host = strings.ToLower(u.Host)
	if u.Port() == "443" && u.Scheme == "https" || u.Port() == "80" && u.Scheme == "http" {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	if u.Path == "" {
		u.Path = "/"
	}
	if dir == "" {
		return account{}, errors.New("missing MCP credential directory")
	}
	return account{
		path:     filepath.Join(dir, "mcp-auth.json"),
		server:   u.String(),
		name:     name,
		key:      "mcp__" + strings.ReplaceAll(name, "-", "_") + "|" + u.String(),
		settings: c.OAuth,
	}, nil
}

func (files Files) target(name string, local bool) (config, account, error) {
	specs, err := new(Set).load(files)
	if err != nil {
		return config{}, account{}, err
	}
	spec, found := specs[name]
	if !found {
		return config{}, account{}, fmt.Errorf("unknown MCP server %q", name)
	}
	if local && spec.source != filepath.Join(".pi", "mcp.json") {
		return config{}, account{}, fmt.Errorf("MCP server %q is not defined in the trusted project", name)
	}
	if !spec.canSignIn() {
		return config{}, account{}, errors.New("OAuth requires an HTTP server without an Authorization header")
	}
	a, err := newAccount(files.AgentDir, name, spec)
	return spec, a, err
}

func (a account) read() (map[string]json.RawMessage, error) {
	entries := map[string]json.RawMessage{}
	data, err := os.ReadFile(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &entries) != nil || entries == nil {
		return nil, errors.New("invalid mcp-auth.json")
	}
	return entries, nil
}

func (a account) decode(raw json.RawMessage) (oauthState, error) {
	var state oauthState
	if raw != nil && (json.Unmarshal(raw, &state) != nil || state.ServerURL != a.server) {
		return state, errors.New("invalid or mismatched MCP credentials")
	}
	return state, nil
}

// Re-read all entries under a cross-process lock. The callback never runs
// during interactive consent. Concurrent refreshes share the winning token.
func (a account) update(ctx context.Context, change func(*oauthState) error) error {
	if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err != nil {
		return err
	}
	lock := flock.New(a.path + ".pi-go.lock")
	defer func() { _ = lock.Close() }()
	wait, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	ok, err := lock.TryLockContext(wait, 50*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("MCP credential store busy")
	}
	entries, err := a.read()
	if err != nil {
		return err
	}
	key := a.key
	if entries[key] == nil && entries[a.server] != nil {
		key = a.server
	}
	state, err := a.decode(entries[key])
	if err != nil {
		return err
	}
	if err := change(&state); err != nil {
		return err
	}
	delete(entries, key)
	if state.ServerURL != "" {
		entries[a.key], err = json.Marshal(state)
		if err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(a.path, raw)
}

func (a account) token(ctx context.Context) (string, error) {
	entries, err := a.read()
	if err != nil {
		return "", err
	}
	if entries[a.key] == nil && entries[a.server] == nil {
		return "", nil
	}
	if _, err := oauthURL(a.server); err != nil {
		return "", err
	}
	if entries[a.key] == nil && entries[a.server] != nil {
		// A legacy URL-only entry belongs to the first named server that claims it.
		var token string
		err = a.update(ctx, func(s *oauthState) error { token = s.Tokens.Access; return nil })
		return token, err
	}
	state, err := a.decode(entries[a.key])
	if err != nil {
		return "", err
	}
	return state.Tokens.Access, nil
}

type signInRequiredError struct {
	name    string
	headers []string
}

func (e *signInRequiredError) Error() string {
	return fmt.Sprintf("sign in with pi mcp login %q", e.name)
}

func (a account) provider() AuthProvider {
	return AuthProvider{Token: a.token, OnUnauthorized: func(ctx context.Context, c UnauthorizedContext) error {
		need := &signInRequiredError{name: a.name, headers: c.WWWAuthenticate}
		if c.Token == "" || c.StatusCode == http.StatusForbidden {
			return need
		}
		return a.update(ctx, func(state *oauthState) error {
			if state.Tokens.Access == "" {
				return need
			}
			if state.Tokens.Access != c.Token {
				return nil
			}
			if state.Tokens.Refresh == "" {
				return need
			}
			err := a.exchange(
				ctx,
				state,
				url.Values{"grant_type": {"refresh_token"}, "refresh_token": {state.Tokens.Refresh}},
			)
			if errors.Is(err, errGrantRejected) {
				return need
			}
			return err
		})
	}}
}

// Logout forgets this account only. The project configuration is never rewritten.
func (files Files) Logout(ctx context.Context, name string, local bool) error {
	_, a, err := files.target(name, local)
	if err != nil {
		return err
	}
	return a.update(ctx, func(state *oauthState) error { *state = oauthState{}; return nil })
}
