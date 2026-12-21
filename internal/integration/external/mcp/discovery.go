package mcp

import (
	"context"
	"encoding/json"
	"fmt"
)

type PromptArgument struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type Prompt struct {
	Name        string           `json:"name"`
	Title       string           `json:"title,omitempty"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
	Size        *int64 `json:"size,omitempty"`
}

type ResourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
}

func (c *Client) ListPrompts(ctx context.Context) ([]Prompt, error) {
	return listAll[Prompt](ctx, c, "prompts/list", "prompts")
}

func (c *Client) ListResources(ctx context.Context) ([]Resource, error) {
	return listAll[Resource](ctx, c, "resources/list", "resources")
}

func (c *Client) ListResourceTemplates(ctx context.Context) ([]ResourceTemplate, error) {
	return listAll[ResourceTemplate](ctx, c, "resources/templates/list", "resourceTemplates")
}

// A failed page or a cursor cycle invalidates the entire result.
func listAll[T any](ctx context.Context, c *Client, method, key string) ([]T, error) {
	var items []T
	err := c.withPeer(ctx, func(ctx context.Context, p *server) error {
		params := object{}
		seen := make(map[string]bool)
		for {
			var page map[string]json.RawMessage
			if err := p.request(ctx, method, params, &page); err != nil {
				return err
			}
			var batch []T
			if err := json.Unmarshal(page[key], &batch); err != nil || batch == nil {
				return fmt.Errorf("invalid MCP %s page", method)
			}
			items = append(items, batch...)
			raw, ok := page["nextCursor"]
			if !ok {
				return nil
			}
			var next string
			if json.Unmarshal(raw, &next) != nil || next == "" || seen[next] {
				return fmt.Errorf("invalid or repeated MCP %s cursor", method)
			}
			seen[next] = true
			params["cursor"] = next
		}
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// GetPrompt returns the protocol result without discarding extension fields.
func (c *Client) GetPrompt(ctx context.Context, name string, args map[string]string) (json.RawMessage, error) {
	params := object{"name": name}
	if args != nil {
		params["arguments"] = args
	}
	return c.read(ctx, "prompts/get", params)
}

// ReadResource keeps both text and blob parts in the original JSON result.
func (c *Client) ReadResource(ctx context.Context, uri string) (json.RawMessage, error) {
	return c.read(ctx, "resources/read", object{"uri": uri})
}

func (c *Client) read(ctx context.Context, method string, params object) (json.RawMessage, error) {
	var data json.RawMessage
	err := c.withPeer(ctx, func(ctx context.Context, p *server) error {
		return p.request(ctx, method, params, &data)
	})
	return data, err
}
