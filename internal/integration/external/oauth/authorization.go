package oauth

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

const (
	anthropicClient = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
)

type authorization struct {
	redirect url.URL
	state    string
	verifier string
}

func (c *client) pkce(
	parent context.Context,
	provider string,
	out io.Writer,
	manual func() (string, error),
) (Credential, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	a := authorization{verifier: oauth2.GenerateVerifier()}
	if provider == "anthropic" {
		a.state = rand.Text()
	}
	var listener net.Listener
	if provider == "anthropic" && manual != nil {
		a.redirect = url.URL{Scheme: "https", Host: "platform.claude.com", Path: "/oauth/code/callback"}
	} else {
		var err error
		listener, err = a.listen()
		if err != nil {
			return Credential{}, err
		}
		defer func() { _ = listener.Close() }()
	}
	if err := c.showLogin(out, a.link(), ""); err != nil {
		return Credential{}, err
	}
	var code string
	var err error
	if manual == nil {
		code, err = a.wait(ctx, listener)
	} else {
		var input string
		input, err = manual()
		if err == nil {
			code, err = a.parseInput(strings.TrimSpace(input))
		}
	}
	if err != nil {
		return Credential{}, err
	}
	if provider == "anthropic" {
		return c.anthropicToken(ctx, map[string]string{
			"grant_type": "authorization_code", "code": code, "state": a.state,
			"redirect_uri": a.redirect.String(), "code_verifier": a.verifier,
		})
	}
	return c.routerToken(ctx, code, a.verifier)
}

func (a *authorization) listen() (net.Listener, error) {
	var ln net.Listener
	if a.state != "" {
		ln, _ = net.Listen("tcp4", "127.0.0.1:53692")
	}
	if ln == nil {
		var err error
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
	}
	a.redirect = url.URL{Scheme: "http", Host: ln.Addr().String(), Path: "/oauth/callback/" + rand.Text()}
	if a.state != "" {
		a.redirect.Host = net.JoinHostPort("localhost", a.redirect.Port())
		a.redirect.Path = "/callback"
	}
	return ln, nil
}

func (a authorization) link() string {
	query := url.Values{
		"code_challenge":        {oauth2.S256ChallengeFromVerifier(a.verifier)},
		"code_challenge_method": {"S256"},
	}
	if a.state == "" {
		query.Set("callback_url", a.redirect.String())
		return "https://openrouter.ai/auth?" + query.Encode()
	}
	query.Set("code", "true")
	query.Set("client_id", anthropicClient)
	query.Set("response_type", "code")
	query.Set("redirect_uri", a.redirect.String())
	query.Set("scope", "user:profile user:inference")
	query.Set("state", a.state)
	return "https://claude.ai/oauth/authorize?" + query.Encode()
}

func (a authorization) parseInput(input string) (string, error) {
	switch {
	case strings.Contains(input, "://"):
		u, err := url.Parse(input)
		if err != nil || u.User != nil || u.Scheme != a.redirect.Scheme || u.Host != a.redirect.Host ||
			u.Path != a.redirect.Path ||
			u.Fragment != "" {
			return "", errors.New("unexpected OAuth redirect")
		}
		return a.queryCode(u.RawQuery)
	case strings.HasPrefix(strings.TrimPrefix(input, "?"), "code="):
		return a.queryCode(strings.TrimPrefix(input, "?"))
	default:
		code, state, exists := strings.Cut(input, "#")
		if code == "" || strings.ContainsAny(code, " \r\n\t") || exists && (state == "" || state != a.state) {
			return "", errors.New("invalid OAuth code or state")
		}
		return code, nil
	}
}

func (a authorization) queryCode(raw string) (string, error) {
	q, err := url.ParseQuery(raw)
	if err != nil || q.Has("error") || len(q["code"]) != 1 || q.Get("code") == "" || len(q["state"]) > 1 ||
		q.Get("state") != a.state {
		return "", errors.New("invalid OAuth response or state")
	}
	return q.Get("code"), nil
}

// redirectCode requires the whole loopback URL in manual mode so the
// receiving host, callback path and anti-forgery state are all checked.
func (a authorization) redirectCode(
	ctx context.Context,
	ln net.Listener,
	manual func() (string, error),
) (string, error) {
	if manual == nil {
		return a.wait(ctx, ln)
	}
	input, err := manual()
	if err != nil {
		return "", err
	}
	input = strings.TrimSpace(input)
	if !strings.HasPrefix(input, "http://") {
		return "", errors.New("paste the complete redirect URL")
	}
	return a.parseInput(input)
}

func (a authorization) wait(ctx context.Context, ln net.Listener) (string, error) {
	return receiveCallback(ctx, ln, a.redirect, a.queryCode)
}

func receiveCallback[T any](
	ctx context.Context,
	ln net.Listener,
	redirect url.URL,
	parse func(string) (T, error),
) (T, error) {
	var empty T
	codes := make(chan T, 1)
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.EscapedPath() != redirect.EscapedPath() || r.Host != redirect.Host {
				http.NotFound(w, r)
				return
			}
			code, err := parse(r.URL.RawQuery)
			if err != nil {
				http.Error(w, "Invalid authorization response", http.StatusBadRequest)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			_, _ = io.WriteString(w, "Code received. Return to the Pi terminal.")
			_ = http.NewResponseController(w).Flush()
			select {
			case codes <- code:
			default:
			}
		}),
	}
	defer func() { _ = server.Close() }()
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	select {
	case <-ctx.Done():
		return empty, ctx.Err()
	case err := <-done:
		return empty, err
	case code := <-codes:
		return code, nil
	}
}
