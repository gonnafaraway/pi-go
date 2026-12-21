package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// MCPRegistry belongs to one extension loader. Registrations never write to
// mcp.json and remain separate from server definitions supplied by the user.
type MCPRegistry struct {
	Validate func(string, json.RawMessage) error
	mu       sync.Mutex
	entries  []MCPRegistration
	revision uint64
}

type MCPRegistration struct {
	Name          string          `json:"name"`
	Config        json.RawMessage `json:"config"`
	ExtensionPath string          `json:"extensionPath"`
	Revision      uint64          `json:"-"`
}

func MCPNamespace(name string) string { return strings.ReplaceAll(name, "-", "_") }

func (r *MCPRegistry) Register(owner, name string, raw json.RawMessage) error {
	if r.Validate == nil {
		return errors.New("MCP registration unavailable")
	}
	if err := r.Validate(name, raw); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	record := MCPRegistration{Name: name, Config: bytes.Clone(raw), ExtensionPath: owner, Revision: r.revision + 1}
	for i, entry := range r.entries {
		if MCPNamespace(name) != MCPNamespace(entry.Name) {
			continue
		}
		if name != entry.Name {
			return fmt.Errorf("MCP server %q conflicts with registered server %q", name, entry.Name)
		}
		if entry.ExtensionPath != owner {
			return fmt.Errorf("MCP server %q is already registered by extension %q", name, entry.ExtensionPath)
		}
		r.entries[i] = record
		r.revision++
		return nil
	}
	r.entries = append(r.entries, record)
	r.revision++
	return nil
}

func (r *MCPRegistry) Unregister(owner, name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, v := range r.entries {
		if v.Name == name && v.ExtensionPath == owner {
			r.entries = slices.Delete(r.entries, i, i+1)
			r.revision++
			return true
		}
	}
	return false
}

func (r *MCPRegistry) List() []MCPRegistration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listLocked()
}

func (r *MCPRegistry) listLocked() []MCPRegistration {
	out := make([]MCPRegistration, len(r.entries))
	for i, v := range r.entries {
		out[i] = v
		out[i].Config = bytes.Clone(v.Config)
	}
	return out
}

func (r *MCPRegistry) Snapshot(previous uint64) ([]MCPRegistration, uint64) {
	if r == nil {
		return nil, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revision == previous {
		return nil, previous
	}
	return r.listLocked(), r.revision
}
