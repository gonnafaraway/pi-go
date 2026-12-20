package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// Options configures one server. Unlike an mcp.json file, headers and
// environment values passed by an SDK caller are literal strings.
type Options struct {
	AuthProvider   AuthProvider
	URL            string
	Headers        map[string]string
	Command        string
	Args           []string
	Dir            string
	Env            map[string]string
	Protocol       string
	TimeoutSeconds int
	ShareRoots     bool
	Watch          Changes
	// ResourceSubscriptions names exact resource URIs on a stateless server.
	ResourceSubscriptions []string
	RequestHandlers       map[string]RequestHandler
	ExtensionResults      map[string]ExtensionResultHandler
}

// Client owns a single negotiated connection and its subscription reader.
type Client struct {
	ctx      context.Context
	stop     context.CancelFunc
	peer     *server
	mu       sync.RWMutex
	watchers sync.WaitGroup
	once     sync.Once
}

// Dial starts a local process or connects to an HTTP endpoint. The supplied
// context controls the whole connection. Close also cancels outstanding calls.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	uris, err := uniqueURIs(opts.ResourceSubscriptions)
	if err != nil {
		return nil, err
	}
	life, stop := context.WithCancel(ctx)
	q := &changeQueue{want: opts.Watch, updates: make(chan Changes, 1), uris: uris, resources: make(chan []string, 1)}
	spec := config{
		auth:       opts.AuthProvider,
		callbacks:  callbacks{requests: maps.Clone(opts.RequestHandlers), results: maps.Clone(opts.ExtensionResults)},
		URL:        opts.URL,
		Headers:    opts.Headers,
		Command:    opts.Command,
		Args:       opts.Args,
		CWD:        opts.Dir,
		Env:        opts.Env,
		Timeout:    opts.TimeoutSeconds,
		Protocol:   opts.Protocol,
		ShareRoots: &opts.ShareRoots,
		literal:    true,
	}
	p, err := openServer(life, "sdk", spec, q)
	if err != nil {
		stop()
		return nil, err
	}
	startup, cancel := context.WithTimeout(life, p.timeout)
	defer cancel()
	if _, err := p.handshake(startup); err != nil {
		stop()
		p.close()
		return nil, err
	}
	if !p.stateless && len(uris) > 0 {
		stop()
		p.close()
		return nil, errors.New("resource subscriptions require a stateless MCP server")
	}
	c := &Client{ctx: life, stop: stop, peer: p}
	if p.stateless && (opts.Watch != (Changes{}) || len(uris) > 0) {
		c.watchers.Go(func() { p.watchChanges(life) })
	}
	context.AfterFunc(life, c.Close)
	return c, nil
}

// Changes returns coalesced list invalidations. Re-list each flagged catalog.
// On a successful reconnect every acknowledged list is marked dirty.
func (c *Client) Changes() <-chan Changes { return c.peer.events.updates }

// ResourceUpdates returns the subscribed URIs whose contents may have
// changed. Call ReadResource to fetch a current copy. A successful reconnect
// invalidates every URI the server has acknowledged.
func (c *Client) ResourceUpdates() <-chan []string { return c.peer.events.resources }

func (c *Client) Close() {
	c.once.Do(func() {
		c.stop()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.watchers.Wait()
		c.peer.close()
		close(c.peer.events.updates)
		close(c.peer.events.resources)
	})
}

// A canceled caller and a closing connection both interrupt the transport.
// Close waits for in-flight readers before closing the notification channel.
func (c *Client) withPeer(ctx context.Context, fn func(context.Context, *server) error) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if err := c.ctx.Err(); err != nil {
		return err
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	return fn(run, c.peer)
}

type ToolDescription struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
	InputSchema  map[string]any  `json:"inputSchema"`
	OutputSchema map[string]any  `json:"outputSchema,omitempty"`
	Annotations  json.RawMessage `json:"annotations,omitempty"`
}

func (c *Client) ListTools(ctx context.Context) ([]ToolDescription, error) {
	var tools []ToolDescription
	err := c.withPeer(ctx, func(ctx context.Context, p *server) error {
		list, err := p.listTools(ctx)
		if err != nil {
			return err
		}
		if p.remote != nil {
			p.remote.setToolHeaders(list.headers)
		}
		tools = list.descriptions
		return nil
	})
	return tools, err
}

// Only the stateless header-mismatch code guarantees rejection before tool
// execution. A transport failure or arbitrary server error must never replay it.
func (p *server) headerMismatch(err error) bool {
	var reply *rejection
	return p.stateless && errors.As(err, &reply) && reply.code == -32020
}

func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	params := object{"name": name}
	if args != nil {
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		params["arguments"] = json.RawMessage(raw)
	}
	var result json.RawMessage
	err := c.withPeer(ctx, func(ctx context.Context, p *server) error {
		err := p.request(ctx, "tools/call", params, &result)
		if !p.headerMismatch(err) {
			return err
		}
		list, err := p.listTools(ctx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list.descriptions, func(t ToolDescription) bool { return t.Name == name }) {
			return fmt.Errorf("MCP tool %q no longer available", name)
		}
		if p.remote != nil {
			p.remote.setToolHeaders(list.headers)
		}
		return p.request(ctx, "tools/call", params, &result)
	})
	return result, err
}
