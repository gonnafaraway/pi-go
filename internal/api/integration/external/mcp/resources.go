package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (s *Set) addResources() {
	for _, spec := range []struct{ name, desc string }{
		{"list_mcp_resources", "List resources on all MCP servers or one server and optional cursor."},
		{"list_mcp_resource_templates", "List MCP resource URI templates."},
		{"read_mcp_resource", "Read a resource by server and URI."},
	} {
		props := object{"server": object{"type": "string"}}
		required := []string{}
		if spec.name == "read_mcp_resource" {
			props["uri"] = object{"type": "string"}
			required = []string{"server", "uri"}
		} else {
			props["cursor"] = object{"type": "string"}
		}
		s.defs = append(s.defs, agent.Tool{Name: spec.name, Description: spec.desc, Parameters: object{"type": "object", "properties": props, "required": required}})
	}
}

func (s *Set) resource(ctx context.Context, name string, args json.RawMessage) (string, error) {
	var a struct{ Server, URI, Cursor string }
	if err := json.Unmarshal(args, &a); err != nil {
		return "", err
	}
	names := slices.Sorted(maps.Keys(s.resources))
	if a.Server != "" {
		if s.resources[a.Server] == nil {
			return "", fmt.Errorf("unknown resource server %q", a.Server)
		}
		names = []string{a.Server}
	}
	if name == "read_mcp_resource" {
		if a.Server == "" || a.URI == "" {
			return "", errors.New("server and uri required")
		}
		var result struct{ Contents []struct{ Text string } }
		if err := s.resources[a.Server].request(ctx, "resources/read", object{"uri": a.URI}, &result); err != nil {
			return "", err
		}
		var text string
		for _, part := range result.Contents {
			text += part.Text
		}
		if text == "" {
			return "", errors.New("resource contains no readable text")
		}
		return text, nil
	}
	if a.Cursor != "" && a.Server == "" {
		return "", errors.New("cursor requires a server")
	}
	method, key := "resources/list", "resources"
	if name == "list_mcp_resource_templates" {
		method, key = "resources/templates/list", "resourceTemplates"
	}
	items := []object{}
	result := object{}
	for _, server := range names {
		cursor := a.Cursor
		seen := map[string]bool{}
		for {
			if seen[cursor] {
				return "", errors.New("repeated resource cursor")
			}
			seen[cursor] = true
			params := object{}
			if cursor != "" {
				params["cursor"] = cursor
			}
			var page map[string]json.RawMessage
			if err := s.resources[server].request(ctx, method, params, &page); err != nil {
				return "", err
			}
			var rows []object
			if err := json.Unmarshal(page[key], &rows); err != nil {
				return "", err
			}
			for _, row := range rows {
				if row == nil {
					continue
				}
				row["server"] = server
				items = append(items, row)
			}
			cursor = ""
			if raw := page["nextCursor"]; raw != nil {
				if err := json.Unmarshal(raw, &cursor); err != nil {
					return "", err
				}
			}
			if a.Server != "" {
				result["server"] = server
				if cursor != "" {
					result["nextCursor"] = cursor
				}
				break
			}
			if cursor == "" {
				break
			}
		}
	}
	result[key] = items
	b, err := json.Marshal(result)
	return string(b), err
}
