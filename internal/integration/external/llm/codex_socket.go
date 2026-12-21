package llm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
)

const (
	socketIdleTTL = 5 * time.Minute
	socketMaxAge  = 45 * time.Minute
)

// CodexSession owns the idle connection for a single CLI instance. Ownership
// moves to one request while it is in flight. Concurrent requests use separate
// connections. Neither credentials nor response prefixes are stored on disk.
type CodexSession struct {
	mu       sync.Mutex
	closed   bool
	idle     *codexSocket
	timer    *time.Timer
	fallback [sha256.Size]byte
}

type codexSocket struct {
	conn     *websocket.Conn
	key      [sha256.Size]byte
	created  time.Time
	previous continuation
}

// Reset drops idle state and a remembered HTTP fallback when the user
// explicitly changes the preferred transport between turns.
func (s *CodexSession) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evict()
	s.fallback = [sha256.Size]byte{}
}

func (s *CodexSession) evict() {
	if s.idle != nil {
		s.timer.Stop()
		_ = s.idle.conn.Close()
		s.idle = nil
	}
}

func (s *CodexSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.evict()
}

func (s *CodexSession) take(key [sha256.Size]byte) (*codexSocket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.fallback == key {
		return nil, false
	}
	if s.idle == nil {
		return nil, true
	}
	if s.idle.key != key || time.Since(s.idle.created) >= socketMaxAge {
		s.evict()
		return nil, true
	}
	entry := s.idle
	s.timer.Stop()
	s.idle = nil
	return entry, true
}

func (s *CodexSession) release(entry *codexSocket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.fallback == entry.key {
		_ = entry.conn.Close()
		return
	}
	s.evict()
	s.idle = entry
	s.timer = time.AfterFunc(socketIdleTTL, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.idle == entry {
			s.evict()
		}
	})
}

func (s *CodexSession) disable(key [sha256.Size]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fallback = key
	if s.idle != nil && s.idle.key == key {
		s.evict()
	}
}

type socketRequest struct {
	url     string
	key     [sha256.Size]byte
	headers http.Header
	dialer  websocket.Dialer
	body    codexRequest
}

func (c Client) socketRequest(ctx context.Context, endpoint string, data []byte) (socketRequest, error) {
	var request socketRequest
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return request, err
	}
	c.setHeaders(req, nil)
	if err := c.codexHeaders(req); err != nil {
		return request, err
	}
	switch req.URL.Scheme {
	case "https":
		req.URL.Scheme = "wss"
	case "http":
		req.URL.Scheme = "ws"
	default:
		return request, errors.New("invalid Codex endpoint")
	}
	headers := req.Header
	headers.Del("Content-Type")
	headers.Del("Accept")
	headers.Set("OpenAI-Beta", "responses_websockets=2026-02-06")
	if c.SessionID == "" {
		id := uuid.NewString()
		headers.Set("session-id", id)
		headers.Set("x-client-request-id", id)
	}
	request.url, request.headers = req.URL.String(), headers
	identity, err := json.Marshal([]any{request.url, headers})
	if err != nil {
		return request, err
	}
	request.key = sha256.Sum256(identity)
	timeout := 15 * time.Second
	if c.WebSocketConnectTimeout != nil {
		timeout = *c.WebSocketConnectTimeout
	}
	request.dialer = websocket.Dialer{HandshakeTimeout: timeout, Proxy: http.ProxyFromEnvironment}
	if transport, ok := c.HTTP.Transport.(*http.Transport); ok {
		request.dialer.Proxy = transport.Proxy
		request.dialer.NetDialContext = transport.DialContext
		request.dialer.TLSClientConfig = transport.TLSClientConfig
		request.dialer.NetDialTLSContext = transport.DialTLSContext
	}
	request.body, err = parseCodexRequest(data)
	return request, err
}

func (r socketRequest) dial(ctx context.Context) (*codexSocket, error) {
	conn, resp, err := r.dialer.DialContext(ctx, r.url, r.headers)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(8 << 20)
	return &codexSocket{conn: conn, key: r.key, created: time.Now()}, nil
}

func (c Client) trySocket(
	ctx context.Context,
	endpoint string,
	data []byte,
	delta func(string),
	m *agent.Message,
	meta catalog.Model,
) (bool, error) {
	if c.Socket == nil || c.Transport == "sse" {
		return false, nil
	}
	if _, ok := c.HTTP.Transport.(*http.Transport); c.HTTP.Transport != nil && !ok {
		// An injected RoundTripper may enforce its own routing or authorization.
		return false, nil
	}
	r, err := c.socketRequest(ctx, endpoint, data)
	if err != nil {
		return true, err
	}
	entry, enabled := c.Socket.take(r.key)
	if !enabled {
		return false, nil
	}
	var continued, limited bool
	for {
		if entry == nil {
			entry, err = r.dial(ctx)
			if err != nil {
				break
			}
		}
		started, err := c.exchange(ctx, entry, r.body, delta, m, meta)
		if err == nil {
			if c.SessionID != "" && ctx.Err() == nil {
				c.Socket.release(entry)
			} else {
				_ = entry.conn.Close()
			}
			return true, ctx.Err()
		}
		_ = entry.conn.Close()
		entry = nil
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		if started {
			// The user has already seen events. Never replay a partial response.
			return true, &interruptedResponseError{transport: "codex websocket", cause: err}
		}
		switch {
		case !continued && errors.Is(err, errPreviousResponse):
			continued = true
		case !limited && errors.Is(err, errConnectionLimit):
			limited = true
		default:
			c.Socket.disable(r.key)
			return false, nil
		}
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	c.Socket.disable(r.key)
	return false, nil
}

// Preserve the cause for diagnostics but disallow an agent-level timeout
// retry after the first response event.
type interruptedResponseError struct {
	transport string
	cause     error
}

func (e *interruptedResponseError) Error() string {
	return e.transport + " interrupted: " + e.cause.Error()
}
func (e *interruptedResponseError) Unwrap() error { return e.cause }

func (c Client) exchange(
	ctx context.Context,
	entry *codexSocket,
	request codexRequest,
	delta func(string),
	m *agent.Message,
	meta catalog.Model,
) (bool, error) {
	conn := entry.conn
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	cached := c.Transport != "websocket"
	previous := continuation{}
	if cached {
		previous = entry.previous
	}
	data, err := request.frame(previous)
	if err != nil {
		return false, err
	}
	if err = conn.SetWriteDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return false, err
	}
	if err = conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return false, err
	}
	idle := c.HTTP.Timeout
	if idle <= 0 {
		idle = 5 * time.Minute
	}
	events := &socketEvents{conn: conn, idle: idle}
	m.Content, err = c.decode(events, delta, m, meta)
	if err == nil && cached {
		entry.previous = c.remember(request, *m)
	} else {
		entry.previous = continuation{}
	}
	return events.started, err
}
