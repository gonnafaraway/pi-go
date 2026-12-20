package mcp

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func registeredConfig(r agent.MCPRegistration, dir string) (config, error) {
	var spec config
	if err := json.Unmarshal(r.Config, &spec); err != nil {
		return config{}, err
	}
	spec.registration = r.Revision
	if dir != "" && spec.canSignIn() {
		a, err := newAccount(dir, r.Name, spec)
		if err != nil {
			return config{}, err
		}
		spec.auth = a.provider()
	}
	return spec, nil
}

func configured(specs map[string]config, name string) bool {
	for key, spec := range specs {
		if spec.registration == 0 && agent.MCPNamespace(key) == agent.MCPNamespace(name) {
			return true
		}
	}
	return false
}

// SyncRegistered applies a complete registry revision at a turn boundary.
// Keep file-configured servers and connections whose registration did not change.
func (s *Session) SyncRegistered() (bool, error) {
	entries, revision := s.registry.Snapshot(s.revision)
	if revision == s.revision {
		return false, nil
	}
	next := make(map[string]config)
	for _, item := range entries {
		if configured(s.specs, item.Name) {
			continue
		}
		spec, err := registeredConfig(item, s.dir)
		if err != nil {
			return false, err
		}
		next[item.Name] = spec
	}
	var failures []error
	changed := false
	for name, c := range s.specs {
		if c.registration == 0 || next[name].registration != 0 {
			continue
		}
		c.Enabled = new(false)
		if err := s.reconnect(s.ctx, name, c); err != nil {
			failures = append(failures, err)
			continue
		}
		s.Set.mu.Lock()
		delete(s.specs, name)
		s.Set.mu.Unlock()
		changed = true
	}
	for _, entry := range entries {
		name := entry.Name
		c, ok := next[name]
		if !ok || s.specs[name].registration == c.registration {
			continue
		}
		s.Set.mu.Lock()
		s.specs[name] = c
		s.Set.mu.Unlock()
		if err := s.reconnect(s.ctx, name, c); err != nil {
			failures = append(failures, fmt.Errorf("MCP server %q: %w", name, err))
		}
		changed = true
	}
	s.revision = revision
	return changed, errors.Join(failures...)
}
