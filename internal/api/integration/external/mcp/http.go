package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

type remote struct {
	auth                  remoteAuth
	client                *http.Client
	url, version, session string
	headers               http.Header
	headerMu              sync.RWMutex
	toolHeaders           map[string][]headerBinding
}

func (r *remote) setToolHeaders(headers map[string][]headerBinding) {
	r.headerMu.Lock()
	defer r.headerMu.Unlock()
	r.toolHeaders = headers
}

func (r *remote) bindingsFor(name string) []headerBinding {
	r.headerMu.RLock()
	defer r.headerMu.RUnlock()
	return r.toolHeaders[name]
}

func newRemote(c config) (*remote, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("invalid MCP URL")
	}
	r := &remote{
		auth:        remoteAuth{provider: c.auth},
		url:         c.URL,
		headers:     make(http.Header),
		toolHeaders: make(map[string][]headerBinding),
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	for k, v := range c.Headers {
		if c.literal {
			r.headers.Set(k, v)
			continue
		}
		var missing string
		value := os.Expand(v, func(key string) string {
			data, ok := os.LookupEnv(key)
			if !ok {
				missing = key
			}
			return data
		})
		if missing != "" {
			return nil, fmt.Errorf("missing MCP header variable %q", missing)
		}
		r.headers.Set(k, value)
	}
	return r, nil
}

func (r *remote) sendHTTP(
	ctx context.Context,
	method string,
	body []byte,
	extra http.Header,
	token string,
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, r.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = r.headers.Clone()
	for k, values := range extra {
		req.Header[k] = values
	}
	if method == http.MethodGet {
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Del("Content-Type")
	} else {
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
	}
	if r.session != "" {
		req.Header.Set("Mcp-Session-Id", r.session)
	}
	if r.version != "" {
		req.Header.Set("Mcp-Protocol-Version", r.version)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return r.client.Do(req)
}

func (r *remote) close() {
	if r.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := r.do(ctx, http.MethodDelete, nil, nil)
	if err == nil {
		_ = resp.Body.Close()
	}
}

func (r *remote) send(ctx context.Context, call *request, dst any) error {
	method, params := call.Method, call.Params
	data, err := json.Marshal(call)
	if err != nil {
		return err
	}
	var mirror http.Header
	if r.version == statelessVersion {
		mirror = statelessHeaders(method, params)
		if method == "tools/call" {
			name, _ := params["name"].(string)
			if err = addToolHeaders(mirror, r.bindingsFor(name), params["arguments"]); err != nil {
				return err
			}
		}
	}
	resp, err := r.do(ctx, http.MethodPost, data, mirror)
	if err != nil {
		return err
	}
	if call.ID != 0 && resp.StatusCode == http.StatusOK && isStream(resp) {
		if method == "initialize" {
			r.session = resp.Header.Get("Mcp-Session-Id")
		}
		return r.readStream(ctx, resp, call, dst)
	}
	defer func() { _ = resp.Body.Close() }()
	if method == "initialize" && (resp.StatusCode == 400 || resp.StatusCode == 405) {
		return &rejection{method: method, message: resp.Status}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %s", method, resp.Status)
	}
	if method == "initialize" {
		r.session = resp.Header.Get("Mcp-Session-Id")
	}
	if call.ID == 0 {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	var msg response
	if err = json.Unmarshal(body, &msg); err != nil {
		return err
	}
	matched, err := call.accept(ctx, msg, dst)
	if err == nil && !matched {
		return errors.New("unexpected MCP response ID")
	}
	return err
}
