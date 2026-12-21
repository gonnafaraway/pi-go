package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

var errConfigChanged = errors.New("MCP configuration changed on disk, use /reload before editing")

func (s *Session) canOverride(c config) bool {
	return s.projectFile != "" && c.override == "" && c.source == filepath.Join(s.dir, "mcp.json") &&
		s.projectFile != c.source
}

func sameEntry(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	// Ignore indentation while retaining the order of wildcard exposure rules.
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

// A menu action changes just one key. Never copy a global command, headers,
// credentials or environment variables into a project override.
func (s *Session) saveSetting(name string, c *config, key string, value any, project bool) error {
	if c.registration != 0 {
		if project {
			return errors.New("project override unavailable")
		}
		return nil
	}
	if project {
		if !s.canOverride(*c) {
			return errors.New("project override unavailable")
		}
		c.override = s.projectFile
	}
	path, expected := c.source, &c.sourceEntry
	if c.override != "" {
		var doc struct{ MCPServers map[string]json.RawMessage }
		data, err := os.ReadFile(c.source)
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &doc) != nil || !sameEntry(doc.MCPServers[name], c.sourceEntry) {
			return errConfigChanged
		}
		path, expected = c.override, &c.overrideEntry
	}
	return changeServer(path, name, func(previous json.RawMessage) (json.RawMessage, error) {
		if !sameEntry(previous, *expected) {
			return nil, errConfigChanged
		}
		fields := map[string]json.RawMessage{}
		if previous != nil && (json.Unmarshal(previous, &fields) != nil || fields == nil) {
			return nil, errConfigChanged
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		fields[key] = raw
		updated, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		*expected = updated
		return updated, nil
	})
}

func (s *Session) setEnabled(name string, c config, enabled, project bool) error {
	if err := s.saveSetting(name, &c, "enabled", enabled, project); err != nil {
		return err
	}
	c.Enabled = new(enabled)
	s.Set.mu.Lock()
	s.specs[name] = c
	s.Set.mu.Unlock()
	return s.reconnect(s.ctx, name, c)
}

// Rebuild exposure from the last successful tools/list. A policy edit must
// not restart a server or make a second network request.
func (s *Session) changeExposure(name string, c config, mode string) error {
	switch mode {
	case "direct", "deferred", "codemode":
	default:
		return errors.New("unsupported MCP exposure")
	}
	set := s.Set
	set.stop()
	set.watchers.Wait()
	defer set.watch(s.ctx)
	set.mu.Lock()
	defer set.mu.Unlock()
	var peer *server
	for _, p := range set.servers {
		if p.name == name {
			peer = p
			break
		}
	}
	var previous *listing
	if peer != nil && peer.listing != nil {
		previous = peer.listing
		next := &listing{names: map[string]string{}, modes: map[string]string{}, headers: previous.headers}
		for _, tool := range previous.descriptions {
			if err := next.register(peer, tool, mode); err != nil {
				return err
			}
		}
		peer.listing = next
		if err := set.rebuild(set.servers, len(set.resources) > 0); err != nil {
			peer.listing = previous
			return err
		}
	}
	if err := s.saveSetting(name, &c, "exposure", mode, false); err != nil {
		if previous != nil {
			peer.listing = previous
			return errors.Join(err, set.rebuild(set.servers, len(set.resources) > 0))
		}
		return err
	}
	c.Exposure = mode
	s.specs[name] = c
	if peer != nil {
		peer.exposure = mode
	}
	return nil
}
