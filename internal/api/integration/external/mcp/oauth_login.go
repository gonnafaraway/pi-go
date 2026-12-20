package mcp

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// LoginPrompt displays the authorization URL and optionally accepts a pasted
// redirect. ReadRedirect must return when its context is cancelled.
type LoginPrompt struct {
	Show         func(string) error
	ReadRedirect func(context.Context) (string, error)
}

// Login checks the server first. Only this explicit command may request consent.
func (files Files) Login(ctx context.Context, name string, local bool, prompt LoginPrompt) (int, error) {
	spec, a, err := files.target(name, local)
	if err != nil {
		return 0, err
	}
	return a.login(ctx, spec, prompt)
}

func (a account) login(ctx context.Context, spec config, prompt LoginPrompt) (int, error) {
	name := a.name
	if _, err := oauthURL(a.server); err != nil {
		return 0, err
	}
	count, err := probeServer(ctx, name, spec)
	var need *signInRequiredError
	if !errors.As(err, &need) {
		return count, err
	}
	metadata, scope := parseChallenge(need.headers)
	discovery, err := a.discover(ctx, metadata)
	if err != nil {
		return 0, err
	}
	if scope == "" {
		scope = a.settings.Scope
		if scope == "" && discovery.Resource != nil {
			scope = strings.Join(discovery.Resource.Scopes, " ")
		}
	}
	state, err := a.authorize(ctx, discovery, scope, prompt)
	if err != nil {
		return 0, err
	}
	if err = a.update(ctx, func(current *oauthState) error { *current = state; return nil }); err != nil {
		return 0, err
	}
	return probeServer(ctx, name, spec)
}

func probeServer(ctx context.Context, name string, c config) (int, error) {
	s := &Set{resources: map[string]*server{}, bindings: map[string]binding{}}
	defer s.Close()
	if err := s.add(ctx, name, c); err != nil {
		return 0, err
	}
	return len(s.inventory), nil
}

func (s oauthSettings) callbackURL() (*url.URL, error) {
	raw := s.CallbackURL
	if raw == "" {
		raw = "http://127.0.0.1/callback"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, u.Hostname()) {
		return nil, errors.New("MCP OAuth callback must use a loopback HTTP address")
	}
	if port := u.Port(); port != "" && s.CallbackPort != 0 && port != strconv.Itoa(s.CallbackPort) {
		return nil, errors.New("MCP OAuth callback port does not match URL")
	}
	return u, nil
}

func (s oauthSettings) listen() (net.Listener, *url.URL, error) {
	u, err := s.callbackURL()
	if err != nil {
		return nil, nil, err
	}
	host := u.Hostname()
	if host == "localhost" {
		host = "127.0.0.1"
	}
	port := u.Port()
	if port == "" {
		port = strconv.Itoa(s.CallbackPort)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, nil, err
	}
	u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	return ln, u, nil
}

func (a account) authorize(
	ctx context.Context,
	d discoveryState,
	scope string,
	prompt LoginPrompt,
) (oauthState, error) {
	state := oauthState{ServerURL: a.server, Discovery: d, Tokens: oauthTokens{Scope: scope}}
	ln, callback, err := a.settings.listen()
	if err != nil {
		return state, err
	}
	defer func() { _ = ln.Close() }()
	state.Client, err = a.register(ctx, d, callback, scope)
	if err != nil {
		return state, err
	}
	client, err := a.client(&state)
	if err != nil {
		return state, err
	}
	verifier := oauth2.GenerateVerifier()
	nonce := rand.Text()
	address, err := oauthURL(d.Server.Authorization)
	if err != nil {
		return state, err
	}
	query := address.Query()
	query.Set("response_type", "code")
	query.Set("client_id", client.ID)
	query.Set("redirect_uri", callback.String())
	query.Set("state", nonce)
	query.Set("code_challenge", oauth2.S256ChallengeFromVerifier(verifier))
	query.Set("code_challenge_method", "S256")
	if d.Resource != nil {
		query.Set("resource", d.Resource.Resource)
	}
	if scope != "" {
		query.Set("scope", scope)
	}
	if slices.Contains(strings.Fields(scope), "offline_access") {
		query.Set("prompt", "consent")
	}
	address.RawQuery = query.Encode()
	if prompt.Show == nil {
		return state, errors.New("MCP sign-in requires a prompt")
	}
	code, err := awaitCallback(ctx, ln, callback, nonce, d.Server, func() error {
		return prompt.Show(address.String())
	}, prompt.ReadRedirect)
	if err != nil {
		return state, err
	}
	err = a.exchange(ctx, &state, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {callback.String()},
	})
	return state, err
}

type callbackResult struct {
	code string
	err  error
}

// Unrelated browser requests must not consume the pending login. Never put
// a URL containing an authorization code into an error or transcript.
func checkRedirect(u, redirect *url.URL, nonce string, server authServer) (callbackResult, bool) {
	if u == nil || u.Scheme != redirect.Scheme || u.Host != redirect.Host || u.User != nil ||
		u.Fragment != "" || u.EscapedPath() != redirect.EscapedPath() {
		return callbackResult{}, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["state"]) != 1 || q.Get("state") != nonce {
		return callbackResult{}, false
	}
	switch {
	case (server.RequireIssuer || q.Has("iss")) && (len(q["iss"]) != 1 || q.Get("iss") != server.Issuer):
		return callbackResult{err: errors.New("MCP sign-in issuer mismatch")}, true
	case q.Has("error") || len(q["code"]) != 1 || q.Get("code") == "":
		return callbackResult{err: errors.New("MCP sign-in was denied or missing a code")}, true
	default:
		return callbackResult{code: q.Get("code")}, true
	}
}

func awaitCallback(
	ctx context.Context,
	ln net.Listener,
	redirect *url.URL,
	nonce string,
	server authServer,
	prompt func() error,
	read func(context.Context) (string, error),
) (string, error) {
	results := make(chan callbackResult, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		u := *r.URL
		u.Scheme, u.Host = "http", r.Host
		result, valid := checkRedirect(&u, redirect, nonce, server)
		if r.Method != http.MethodGet || !valid {
			http.Error(w, "Invalid sign-in callback", http.StatusBadRequest)
			return
		}
		select {
		case results <- result:
			if result.err != nil {
				http.Error(w, "Sign-in failed", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, "Return to pi-go to check the sign-in. You can close this tab.")
		default:
			http.Error(w, "Callback already received", http.StatusConflict)
		}
	})
	srv := http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      5 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case results <- callbackResult{err: fmt.Errorf("MCP callback: %w", err)}:
			default:
			}
		}
	}()
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
	}()
	if err := prompt(); err != nil {
		return "", err
	}
	if read != nil {
		input, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		defer func() { cancel(); <-done }()
		go func() {
			defer close(done)
			text, err := read(input)
			if input.Err() != nil || text == "" && err == nil {
				return
			}
			result := callbackResult{err: err}
			if err == nil {
				u, parseErr := url.Parse(strings.TrimSpace(text))
				var valid bool
				result, valid = checkRedirect(u, redirect, nonce, server)
				if parseErr != nil || !valid {
					result.err = errors.New("invalid MCP sign-in redirect")
				}
			}
			select {
			case results <- result:
			case <-input.Done():
			}
		}()
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case result := <-results:
		return result.code, result.err
	}
}
