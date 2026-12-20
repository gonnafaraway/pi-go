package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Older servers register individual URIs for the lifetime of the session.
// A session cannot be exposed to a caller with a partially registered set.
func (p *server) subscribeResources(ctx context.Context, hello handshake, uris []string) error {
	if p.stateless || len(uris) == 0 {
		return nil
	}
	var capability struct{ Subscribe bool }
	if json.Unmarshal(hello.Capabilities["resources"], &capability) != nil || !capability.Subscribe {
		return errors.New("MCP server does not support resource subscriptions")
	}
	for _, uri := range uris {
		var result json.RawMessage
		if err := p.request(ctx, "resources/subscribe", object{"uri": uri}, &result); err != nil {
			return fmt.Errorf("subscribe to MCP resource %q: %w", uri, err)
		}
	}
	return nil
}

func (p *server) statefulNotification(msg response) {
	switch msg.Method {
	case "notifications/cancelled":
		p.incoming.cancel(msg.Params)
	case "notifications/resources/updated":
		if p.events == nil || len(p.events.uris) == 0 {
			return
		}
		var params struct{ URI string }
		if json.Unmarshal(msg.Params, &params) == nil && params.URI != "" {
			p.events.publishResources(map[string]bool{params.URI: true})
		}
	default:
		p.notify(changeFor(msg.Method))
	}
}

// watchHTTP runs independently of tool calls. Each reconnect resumes only
// this GET stream's own cursor, never a pending tool's response.
func (p *server) watchHTTP(ctx context.Context) {
	ctx, cancel := context.WithCancelCause(ctx)
	call := &request{peer: p, handlers: new(sync.WaitGroup), fail: cancel}
	defer call.handlers.Wait()
	defer cancel(nil)
	var cursor streamCursor
	for attempt := 0; ctx.Err() == nil; {
		again := p.readNotifications(ctx, &cursor, call)
		if !again || ctx.Err() != nil {
			return
		}
		if cursor.received {
			attempt = 0
		}
		if attempt >= 5 {
			return
		}
		if err := cursor.wait(ctx, attempt); err != nil {
			return
		}
		cursor.received = false
		attempt++
	}
}

func (p *server) readNotifications(ctx context.Context, cursor *streamCursor, call *request) bool {
	headers := make(http.Header)
	if cursor.id != "" {
		headers.Set("Last-Event-Id", cursor.id)
	}
	resp, err := p.remote.do(ctx, http.MethodGet, nil, headers)
	if err != nil {
		var network *url.Error
		return errors.As(err, &network)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || !isStream(resp) {
		return retryableStatus(resp.StatusCode)
	}
	if cursor.reopened {
		p.notify(p.requestedChanges())
		if p.events != nil && len(p.events.uris) > 0 {
			p.events.publishResources(p.events.acceptedURIs(p.events.uris))
		}
	}
	cursor.reopened = true
	start := time.Now()
	_, err = cursor.consume(ctx, resp.Body, call, nil)
	cursor.received = cursor.received || time.Since(start) > 30*time.Second
	return err == nil
}

func retryableStatus(status int) bool {
	switch status {
	case 408, 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}
