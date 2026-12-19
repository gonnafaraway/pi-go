package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type remote struct {
	client                *http.Client
	url, version, session string
	headers               http.Header
}

func newRemote(c config) (*remote, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("invalid MCP URL")
	}
	r := &remote{
		url:     c.URL,
		headers: make(http.Header),
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	for k, v := range c.Headers {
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

func (r *remote) do(ctx context.Context, method string, body io.Reader, extra http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, r.url, body)
	if err != nil {
		return nil, err
	}
	req.Header = r.headers.Clone()
	for k, values := range extra {
		req.Header[k] = values
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	if r.session != "" {
		req.Header.Set("Mcp-Session-Id", r.session)
	}
	if r.version != "" {
		req.Header.Set("Mcp-Protocol-Version", r.version)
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

func (r *remote) send(ctx context.Context, id int, method string, params object, dst any) error {
	payload := object{"jsonrpc": "2.0", "method": method}
	if id != 0 {
		payload["id"] = id
		payload["params"] = params
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var mirror http.Header
	if r.version == statelessVersion {
		mirror = statelessHeaders(method, params)
	}
	resp, err := r.do(ctx, http.MethodPost, bytes.NewReader(data), mirror)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if method == "initialize" && (resp.StatusCode == 400 || resp.StatusCode == 405) {
		return &rejection{method, resp.Status}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %s", method, resp.Status)
	}
	if method == "initialize" {
		r.session = resp.Header.Get("Mcp-Session-Id")
	}
	if id == 0 {
		return nil
	}
	accept := func(raw []byte) (bool, error) {
		var response struct {
			ID     json.RawMessage
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			return false, err
		}
		if string(response.ID) != fmt.Sprint(id) {
			return false, nil
		}
		if response.Error != nil {
			return false, &rejection{method, response.Error.Message}
		}
		return true, json.Unmarshal(response.Result, dst)
	}
	reader := io.LimitReader(resp.Body, 16<<20)
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		b, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		matched, err := accept(b)
		if err == nil && !matched {
			return errors.New("unexpected MCP response ID")
		}
		return err
	}
	scan := bufio.NewScanner(reader)
	scan.Buffer(nil, 16<<20)
	var lines []string
	for scan.Scan() {
		line := scan.Text()
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			lines = append(lines, strings.TrimPrefix(data, " "))
		}
		if line != "" || len(lines) == 0 {
			continue
		}
		matched, err := accept([]byte(strings.Join(lines, "\n")))
		if err != nil || matched {
			return err
		}
		lines = nil
	}
	return errors.Join(io.ErrUnexpectedEOF, scan.Err())
}
