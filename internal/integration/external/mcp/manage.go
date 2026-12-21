package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

type ToolInfo struct {
	Description string `json:"-"`
	Name        string `json:"name"`
	Exposure    string `json:"exposure"`
}

type Status struct {
	Name         string            `json:"name"`
	State        string            `json:"state"`
	Exposure     string            `json:"exposure"`
	Tools        []string          `json:"tools"`
	ToolExposure map[string]string `json:"toolExposure,omitempty"`
	Enabled      bool              `json:"enabled"`
	Resources    bool              `json:"resources,omitempty"`
	Scope        string            `json:"scope"`
	Transport    string            `json:"transport"`
	Error        string            `json:"error,omitempty"`
}

// Inspect isolates connection failures so a broken server cannot hide the others.
func (files Files) Inspect(ctx context.Context) ([]Status, error) {
	specs, err := new(Set).load(files)
	if err != nil {
		return nil, err
	}
	result := []Status{}
	for _, name := range slices.Sorted(maps.Keys(specs)) {
		c := specs[name]
		row := Status{
			Name:         name,
			State:        "disabled",
			Exposure:     rules(nil).mode("", c.Exposure),
			Tools:        []string{},
			ToolExposure: map[string]string{},
			Scope:        "user",
			Transport:    "stdio",
		}
		if c.source == filepath.Join(".pi", "mcp.json") {
			row.Scope = "project"
		}
		if c.URL != "" {
			row.Transport = "http"
		}
		if c.Enabled == nil || *c.Enabled {
			row.Enabled = true
			s := &Set{resources: map[string]*server{}, bindings: map[string]binding{}}
			if err := s.add(ctx, name, c); err != nil {
				row.State = "error"
				row.Error = err.Error()
			} else {
				row.State = "connected"
				row.Resources = len(s.resources) > 0
				for _, tool := range s.inventory {
					row.Tools = append(row.Tools, tool.Name)
					if tool.Exposure != row.Exposure {
						row.ToolExposure[tool.Name] = tool.Exposure
					}
				}
			}
			s.Close()
		}
		result = append(result, row)
	}
	return result, nil
}

// Edit atomically replaces one entry, preserving other servers and ordered rules.
func Edit(path, name string, entry map[string]any) error {
	return changeServer(path, name, func(previous json.RawMessage) (json.RawMessage, error) {
		if entry == nil {
			if previous == nil {
				return nil, fmt.Errorf("unknown MCP server %q", name)
			}
			return nil, nil
		}
		raw, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		var spec config
		if err := json.Unmarshal(raw, &spec); err != nil {
			return nil, err
		}
		if !validExposure(spec.Exposure) {
			return nil, errors.New("invalid MCP exposure")
		}
		return raw, nil
	})
}

func changeServer(path, name string, change func(json.RawMessage) (json.RawMessage, error)) error {
	doc := map[string]json.RawMessage{}
	servers := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(data, &doc) != nil || doc == nil {
			return errors.New("invalid MCP configuration")
		}
		if raw, ok := doc["mcpServers"]; ok {
			if json.Unmarshal(raw, &servers) != nil || servers == nil {
				return errors.New("invalid mcpServers object")
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	updated, err := change(servers[name])
	if err != nil {
		return err
	}
	if updated == nil {
		delete(servers, name)
	} else {
		servers[name] = updated
	}
	doc["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return err
	}
	data, err = json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(path, data)
}

func writePrivate(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".mcp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(append(data, '\n'))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
