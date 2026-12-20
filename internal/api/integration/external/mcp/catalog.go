package mcp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// A listing is built away from the active tools. A rejected page, duplicate
// name or interrupted request leaves the previous complete listing in place.
type listing struct {
	descriptions []ToolDescription
	tools        []agent.Tool
	info         []ToolInfo
	names        map[string]string
	modes        map[string]string
	headers      map[string][]headerBinding
}

var invalidToolChar = regexp.MustCompile(`[^a-zA-Z0-9_]`)

func (p *server) listTools(ctx context.Context) (*listing, error) {
	out := &listing{names: map[string]string{}, modes: map[string]string{}, headers: map[string][]headerBinding{}}
	params := object{}
	seen := map[string]bool{}
	for {
		var page struct {
			Tools      []ToolDescription
			NextCursor string
		}
		if err := p.request(ctx, "tools/list", params, &page); err != nil {
			return nil, err
		}
		if page.Tools == nil {
			return nil, errors.New("missing MCP tools array")
		}
		for _, t := range page.Tools {
			if t.Name == "" {
				return nil, errors.New("empty MCP tool name")
			}
			if p.stateless && p.remote != nil {
				headers, ok := toolHeaders(t.InputSchema)
				if !ok {
					continue
				}
				if len(headers) > 0 {
					out.headers[t.Name] = headers
				}
			}
			if p.events != nil {
				if _, exists := out.names[t.Name]; exists {
					return nil, fmt.Errorf("duplicate MCP tool %q", t.Name)
				}
				out.names[t.Name] = t.Name
				out.descriptions = append(out.descriptions, t)
				continue
			}
			if err := out.register(p, t, p.exposure); err != nil {
				return nil, err
			}
		}
		if page.NextCursor == "" {
			return out, nil
		}
		if seen[page.NextCursor] {
			return nil, errors.New("repeated tools cursor")
		}
		seen[page.NextCursor] = true
		params["cursor"] = page.NextCursor
	}
}

func (out *listing) register(p *server, t ToolDescription, exposure string) error {
	out.descriptions = append(out.descriptions, t)
	key := invalidToolChar.ReplaceAllString("mcp__"+p.name+"__"+t.Name, "_")
	if _, ok := out.names[key]; ok {
		return fmt.Errorf("duplicate tool %q", key)
	}
	mode := p.rules.mode(t.Name, exposure)
	if mode == "direct" && !declarable(t.InputSchema) {
		mode = "codemode"
	}
	out.info = append(out.info, ToolInfo{Name: t.Name, Exposure: mode, Description: t.Description})
	if mode == "hidden" {
		return nil
	}
	out.names[key] = t.Name
	out.modes[key] = mode
	out.tools = append(out.tools, agent.Tool{Name: key, Description: t.Description, Parameters: t.InputSchema})
	return nil
}

func (s *Set) merge(p *server, data *listing) error {
	if s.exposure == nil {
		s.exposure = map[string]string{}
	}
	for _, tool := range data.tools {
		if _, ok := s.bindings[tool.Name]; ok {
			return fmt.Errorf("duplicate tool %q", tool.Name)
		}
	}
	for _, tool := range data.tools {
		key := tool.Name
		s.exposure[key] = data.modes[key]
		s.bindings[key] = binding{p, data.names[key]}
	}
	s.inventory = append(s.inventory, data.info...)
	s.defs = append(s.defs, data.tools...)
	return nil
}

func (p *server) invalidate() {
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

func (s *Set) watch(ctx context.Context) {
	ctx, s.stop = context.WithCancel(ctx)
	for _, p := range s.servers {
		if p.listing == nil {
			continue
		}
		if p.listenChanges {
			s.watchers.Go(func() { p.watchChanges(ctx) })
		}
		s.watchers.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-p.changed:
					if ctx.Err() != nil {
						return
					}
					_ = s.refresh(ctx, p)
				}
				// Coalesce bursts and bound rediscovery when a server sends
				// another notification as part of every tools/list response.
				select {
				case <-ctx.Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
			}
		})
	}
}

func (s *Set) refresh(ctx context.Context, p *server) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	data, err := p.listTools(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	previous := p.listing
	p.listing = data
	if err := s.rebuild(s.servers, len(s.resources) > 0); err != nil {
		p.listing = previous
		return err
	}
	if p.remote != nil {
		p.remote.setToolHeaders(data.headers)
	}
	return nil
}

// Reapply the original tool policy after a list change or reconnect.
// The caller holds s.mu. Publish the entire catalog only after validation.
func (s *Set) rebuild(servers []*server, resources bool) error {
	next := newToolSet(s.local)
	for _, peer := range servers {
		if peer.listing != nil {
			if err := next.merge(peer, peer.listing); err != nil {
				return err
			}
		}
	}
	if resources {
		next.addResources()
	}
	next.filter(s.include, s.exclude)
	s.inventory, s.defs = next.inventory, next.defs
	s.bindings, s.exposure = next.bindings, next.exposure
	return nil
}

// Exposure reports the current policy of a selected tool. Runtime wrappers
// consult this again when a new declaration appears during a session.
func (s *Set) Exposure(name string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.exposure[name]
}

func (s *Set) HasDeferred() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, mode := range s.exposure {
		if mode == "deferred" {
			return true
		}
	}
	return false
}

func (s *Set) binding(name string) (binding, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.bindings[name]
	return b, ok
}
