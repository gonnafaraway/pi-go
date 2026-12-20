package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/service/attachment"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (s *Set) Parallel(name string) bool {
	p, ok := s.local.(chat.ParallelTools)
	return ok && p.Parallel(name)
}

type part struct {
	Type, Text, Data, URI, Name, Description string
	MIMEType                                 *string
	Title                                    *string
	Size                                     *int64
	Blob                                     *string
	Resource                                 *part
}

func stringOr(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func decodeParts(server string, parts []part, save outputSaver) ([]agent.Block, error) {
	var blocks []agent.Block
	for _, p := range parts {
		if p.Type == "resource" && p.Resource != nil {
			p = *p.Resource
		}
		mime := stringOr(p.MIMEType, "")
		switch {
		case p.Type == "resource_link":
			blocks = append(blocks, agent.Text(resourceLink(server, p))...)
		case p.Type == "text" || p.Type == "" && p.Blob == nil:
			blocks = append(blocks, agent.Text(p.Text)...)
		case p.Type == "image" || p.Blob != nil:
			raw := p.Data
			if p.Blob != nil {
				raw = *p.Blob
			}
			data, err := base64.StdEncoding.DecodeString(raw)
			if err != nil {
				return nil, fmt.Errorf("MCP attachment: %w", err)
			}
			if p.Blob != nil && !strings.HasPrefix(mime, "image/") {
				blocks = append(blocks, agent.Text(resourceText(p, data, save))...)
				continue
			}
			b, note, err := attachment.Prepare(data, mime)
			if err != nil {
				return nil, fmt.Errorf("MCP image: %w", err)
			}
			if note != "" {
				blocks = append(blocks, agent.Text(note)...)
			}
			blocks = append(blocks, b)
		case p.Type == "audio":
			blocks = append(blocks, agent.Text("[audio "+mime+" omitted]")...)
		default:
			blocks = append(blocks, agent.Text("[unsupported MCP content "+p.Type+"]")...)
		}
	}
	return limitOutput(blocks, save), nil
}

func resourceBlocks(server, uri string, contents []part) ([]agent.Block, error) {
	if len(contents) == 0 {
		return agent.Text("Resource " + uri + " is empty."), nil
	}
	var parts []part
	for _, p := range contents {
		if len(contents) > 1 && p.URI != "" {
			parts = append(parts, part{Type: "text", Text: p.URI + ":"})
		}
		parts = append(parts, p)
	}
	return decodeParts(server, parts, saveOutput)
}

func textParts(blocks []agent.Block) string {
	var text []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			text = append(text, b.Text)
		case "image":
			text = append(text, "[Image: "+b.MIMEType+"]")
		}
	}
	return strings.Join(text, "\n")
}

func (s *Set) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	blocks, err := s.ExecuteContent(ctx, name, args)
	return textParts(blocks), err
}

func resourceTool(name string) bool {
	return name == "list_mcp_resources" || name == "list_mcp_resource_templates" || name == "read_mcp_resource"
}

func (s *Set) ExecuteContent(ctx context.Context, name string, args json.RawMessage) ([]agent.Block, error) {
	result, err := s.ExecuteResult(ctx, agent.Block{Name: name, Arguments: args})
	if err != nil {
		return nil, err
	}
	return result.ModelContent(name)
}

func (s *Set) ExecuteResult(ctx context.Context, call agent.Block) (chat.ToolResult, error) {
	if len(s.resources) > 0 && resourceTool(call.Name) {
		return s.resourceResult(ctx, call.Name, call.Arguments)
	}
	b, ok := s.binding(call.Name)
	if !ok {
		return chat.DispatchResult(ctx, s.local, call)
	}
	var raw map[string]json.RawMessage
	request := func() error {
		return b.server.request(ctx, "tools/call", object{"name": b.name, "arguments": call.Arguments}, &raw)
	}
	err := request()
	if b.server.headerMismatch(err) {
		if err := s.refresh(ctx, b.server); err != nil {
			return chat.ToolResult{}, err
		}
		if current, ok := s.binding(call.Name); !ok || current != b {
			return chat.ToolResult{}, errors.New("MCP tool changed during rediscovery")
		}
		raw = nil
		err = request()
	}
	if err != nil {
		return chat.ToolResult{}, err
	}
	return toolResult(b.server.name, raw)
}

func toolResult(server string, raw map[string]json.RawMessage) (chat.ToolResult, error) {
	delete(raw, "_meta")
	var parts []part
	if content := raw["content"]; content != nil {
		if err := json.Unmarshal(content, &parts); err != nil {
			return chat.ToolResult{}, err
		}
	}
	var isError bool
	if flag := raw["isError"]; flag != nil {
		if err := json.Unmarshal(flag, &isError); err != nil {
			return chat.ToolResult{}, err
		}
	}
	if data := raw["structuredContent"]; len(parts) == 0 && len(data) != 0 {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, data, "", "  "); err != nil {
			return chat.ToolResult{}, err
		}
		parts = []part{{Type: "text", Text: formatted.String()}}
	}
	blocks, err := decodeParts(server, parts, saveOutput)
	return chat.ToolResult{Content: blocks, StructuredContent: raw, IsError: isError}, err
}

func (s *Set) resourceResult(ctx context.Context, name string, args json.RawMessage) (chat.ToolResult, error) {
	if !slices.ContainsFunc(s.Definitions(), func(t agent.Tool) bool { return t.Name == name }) {
		return chat.ToolResult{}, errors.New("resource tool disabled")
	}
	if name != "read_mcp_resource" {
		text, err := s.resource(ctx, name, args)
		if err != nil {
			return chat.ToolResult{}, err
		}
		return chat.ToolResult{
			Content:           limitOutput(agent.Text(text), saveOutput),
			StructuredContent: json.RawMessage(text),
		}, nil
	}
	var a struct{ Server, URI string }
	if err := json.Unmarshal(args, &a); err != nil {
		return chat.ToolResult{}, err
	}
	server := s.resources[a.Server]
	if server == nil || a.URI == "" {
		return chat.ToolResult{}, errors.New("known server and uri required")
	}
	var result struct{ Contents json.RawMessage }
	if err := server.request(ctx, "resources/read", object{"uri": a.URI}, &result); err != nil {
		return chat.ToolResult{}, err
	}
	var contents []part
	if err := json.Unmarshal(result.Contents, &contents); err != nil {
		return chat.ToolResult{}, err
	}
	blocks, err := resourceBlocks(a.Server, a.URI, contents)
	payload := object{"server": a.Server, "uri": a.URI, "contents": result.Contents}
	return chat.ToolResult{Content: blocks, StructuredContent: payload}, err
}
