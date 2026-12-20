package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
	Type, Text, Data, MIMEType, URI, Blob, Name string
	Resource                                    *part
}

func decodeParts(parts []part) ([]agent.Block, error) {
	var blocks []agent.Block
	for _, p := range parts {
		if p.Type == "resource" && p.Resource != nil {
			p = *p.Resource
		}
		switch {
		case p.Type == "resource_link":
			blocks = append(blocks, agent.Text(strings.TrimSpace(p.Name+" "+p.URI))...)
		case p.Type == "text" || p.Text != "":
			blocks = append(blocks, agent.Text(p.Text)...)
		case p.Type == "image" || p.Blob != "":
			raw := p.Data
			if p.Blob != "" {
				raw = p.Blob
			}
			data, err := base64.StdEncoding.DecodeString(raw)
			if err != nil {
				return nil, fmt.Errorf("MCP attachment: %w", err)
			}
			if p.MIMEType == "" {
				p.MIMEType = http.DetectContentType(data)
			}
			if !strings.HasPrefix(p.MIMEType, "image/") {
				blocks = append(
					blocks,
					agent.Text(fmt.Sprintf("[Binary resource %s, %s, %d bytes]", p.URI, p.MIMEType, len(data)))...)
				continue
			}
			b, note, err := attachment.Prepare(data, p.MIMEType)
			if err != nil {
				return nil, fmt.Errorf("MCP image: %w", err)
			}
			if note != "" {
				blocks = append(blocks, agent.Text(note)...)
			}
			blocks = append(blocks, b)
		case p.Type == "audio":
			blocks = append(blocks, agent.Text("[Audio omitted: "+p.MIMEType+"]")...)
		}
	}
	return blocks, nil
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
	if len(s.resources) > 0 && resourceTool(name) {
		if !slices.ContainsFunc(s.Definitions(), func(t agent.Tool) bool { return t.Name == name }) {
			return nil, errors.New("resource tool disabled")
		}

		if name != "read_mcp_resource" {
			text, err := s.resource(ctx, name, args)
			return agent.Text(text), err
		}
		var a struct{ Server, URI string }
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		server := s.resources[a.Server]
		if server == nil || a.URI == "" {
			return nil, errors.New("known server and uri required")
		}
		var result struct{ Contents []part }
		if err := server.request(ctx, "resources/read", object{"uri": a.URI}, &result); err != nil {
			return nil, err
		}
		return decodeParts(result.Contents)
	}
	b, ok := s.binding(name)
	if !ok {
		if name == "read" {
			if local, ok := s.local.(chat.ContentTools); ok {
				return local.ExecuteContent(ctx, name, args)
			}
		}
		text, err := s.local.Execute(ctx, name, args)
		return agent.Text(text), err
	}

	var result struct {
		Content           []part
		StructuredContent json.RawMessage
		IsError           bool
	}
	call := func() error {
		return b.server.request(ctx, "tools/call", object{"name": b.name, "arguments": args}, &result)
	}
	err := call()
	if b.server.headerMismatch(err) {
		if err := s.refresh(ctx, b.server); err != nil {
			return nil, err
		}
		if current, ok := s.binding(name); !ok || current != b {
			return nil, errors.New("MCP tool changed during rediscovery")
		}
		err = call()
	}
	if err != nil {
		return nil, err
	}
	blocks, err := decodeParts(result.Content)
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		blocks = agent.Text(string(result.StructuredContent))
	}
	if result.IsError {
		return nil, fmt.Errorf("%s: %s", name, textParts(blocks))
	}
	return blocks, nil
}
