// Package mcp connects configured MCP servers over stdio or Streamable HTTP.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type config struct {
	URL          string
	Headers      map[string]string
	Command, CWD string
	Args         []string
	Env          map[string]string
	Enabled      *bool
}
type server struct {
	remote *remote
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Scanner
	seq    int
}
type binding struct {
	server *server
	name   string
}
type Set struct {
	resources map[string]*server
	local     chat.Tools
	defs      []agent.Tool
	servers   []*server
	bindings  map[string]binding
}
type object = map[string]any

func Connect(ctx context.Context, local chat.Tools, file string) (*Set, error) {
	set := &Set{resources: map[string]*server{}, local: local, defs: slices.Clone(local.Definitions()), bindings: map[string]binding{}}
	if file == "" {
		return set, nil
	}
	servers := map[string]config{}
	for _, path := range filepath.SplitList(file) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var cfg struct{ MCPServers map[string]config }
		if err = json.Unmarshal(b, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for name, spec := range cfg.MCPServers {
			if old, ok := servers[name]; ok && spec.Command == "" && spec.URL == "" {
				if spec.Enabled != nil {
					old.Enabled = spec.Enabled
				}
				spec = old
			}
			servers[name] = spec
		}
	}
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		spec := servers[name]
		if spec.Enabled != nil && !*spec.Enabled {
			continue
		}
		if err := set.add(ctx, name, spec); err != nil {
			set.Close()
			return nil, fmt.Errorf("MCP server %q: %w", name, err)
		}
	}
	if len(set.resources) > 0 {
		set.addResources()
	}
	return set, nil
}

func (s *Set) Close() {
	for _, p := range s.servers {
		if p.remote != nil {
			p.remote.close()
			continue
		}
		_ = p.in.Close()
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
	s.servers = nil
}

func (s *Set) add(ctx context.Context, name string, c config) error {
	if c.URL != "" {
		if c.Command != "" {
			return errors.New("choose either command or url")
		}
		remote, err := newRemote(c)
		if err != nil {
			return err
		}
		return s.initialize(ctx, name, &server{remote: remote})
	}
	if c.Command == "" {
		return errors.New("expected a stdio command")
	}
	cmd := exec.CommandContext(ctx, c.Command, c.Args...)
	cmd.Dir = c.CWD
	cmd.Env = cmd.Environ()
	for key, value := range c.Env {
		cmd.Env = append(cmd.Env, key+"="+os.ExpandEnv(value))
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	p := &server{cmd: cmd, in: in, out: bufio.NewScanner(out)}
	p.out.Buffer(nil, 16<<20)
	return s.initialize(ctx, name, p)
}

func (s *Set) initialize(ctx context.Context, name string, p *server) error {
	s.servers = append(s.servers, p)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var hello struct {
		ProtocolVersion string
		Capabilities    map[string]json.RawMessage
	}
	err := p.request(ctx, "initialize", object{"protocolVersion": "2025-06-18", "capabilities": object{}, "clientInfo": object{"name": "pi-go", "version": "0.1.0"}}, &hello)
	if err != nil {
		return err
	}
	if hello.ProtocolVersion == "" {
		return errors.New("missing protocol version")
	}
	if p.remote != nil {
		p.remote.version = hello.ProtocolVersion
		err = p.remote.send(ctx, 0, "notifications/initialized", nil, nil)
	} else {
		err = json.NewEncoder(p.in).Encode(object{"jsonrpc": "2.0", "method": "notifications/initialized"})
	}
	if err != nil {
		return err
	}
	if hello.Capabilities["resources"] != nil {
		s.resources[name] = p
	}
	if hello.Capabilities != nil && hello.Capabilities["tools"] == nil {
		return nil
	}
	clean := regexp.MustCompile(`[^a-zA-Z0-9_]`)
	params := object{}
	for {
		var page struct {
			Tools []struct {
				Name, Description string
				InputSchema       object
			}
			NextCursor string
		}
		if err = p.request(ctx, "tools/list", params, &page); err != nil {
			return err
		}
		for _, t := range page.Tools {
			key := clean.ReplaceAllString("mcp__"+name+"__"+t.Name, "_")
			if _, ok := s.bindings[key]; ok {
				return fmt.Errorf("duplicate tool %q", key)
			}
			s.bindings[key] = binding{p, t.Name}
			s.defs = append(s.defs, agent.Tool{Name: key, Description: t.Description, Parameters: t.InputSchema})
		}
		if page.NextCursor == "" {
			return nil
		}
		params["cursor"] = page.NextCursor
	}
}

func (p *server) request(ctx context.Context, method string, params object, dst any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.seq++
	if p.remote != nil {
		return p.remote.send(ctx, p.seq, method, params, dst)
	}
	stop := context.AfterFunc(ctx, func() { _ = p.cmd.Process.Kill() })
	defer stop()
	enc := json.NewEncoder(p.in)
	if err := enc.Encode(object{"jsonrpc": "2.0", "id": p.seq, "method": method, "params": params}); err != nil {
		return err
	}
	for p.out.Scan() {
		var msg struct {
			ID     json.RawMessage
			Method string
			Error  *struct{ Message string }
			Result json.RawMessage
		}
		if err := json.Unmarshal(p.out.Bytes(), &msg); err != nil {
			return err
		}
		if msg.ID == nil {
			continue
		}
		if msg.Method != "" {
			answer := object{"jsonrpc": "2.0", "id": msg.ID}
			if msg.Method == "ping" {
				answer["result"] = object{}
			} else {
				answer["error"] = object{"code": -32601, "message": "unsupported method"}
			}
			if err := enc.Encode(answer); err != nil {
				return err
			}
			continue
		}
		if string(msg.ID) != fmt.Sprint(p.seq) {
			continue
		}
		if msg.Error != nil {
			return fmt.Errorf("%s: %s", method, msg.Error.Message)
		}
		return json.Unmarshal(msg.Result, dst)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(io.ErrUnexpectedEOF, p.out.Err())
}

func (s *Set) Definitions() []agent.Tool { return s.defs }
func (s *Set) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	if len(s.resources) > 0 && (name == "list_mcp_resources" || name == "list_mcp_resource_templates" || name == "read_mcp_resource") {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return s.resource(ctx, name, args)
	}
	b, ok := s.bindings[name]
	if !ok {
		return s.local.Execute(ctx, name, args)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var result struct {
		Content           []struct{ Type, Text string }
		StructuredContent json.RawMessage
		IsError           bool
	}
	if err := b.server.request(ctx, "tools/call", object{"name": b.name, "arguments": args}, &result); err != nil {
		return "", err
	}
	var parts []string
	for _, block := range result.Content {
		if block.Type == "text" {
			parts = append(parts, block.Text)
		}
	}
	if len(parts) == 0 {
		parts = append(parts, string(result.StructuredContent))
	}
	value := strings.Join(parts, "\n")
	if result.IsError {
		return "", fmt.Errorf("%s: %s", name, value)
	}
	return value, nil
}
