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
	"sync/atomic"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type config struct {
	source                string
	Exposure, Description string
	ToolExposure          rules `json:"toolExposure,omitempty"`
	Protocol              string
	Timeout               int
	URL                   string
	Headers               map[string]string
	Command, CWD          string
	Args                  []string
	Env                   map[string]string
	Enabled               *bool
	ShareRoots            *bool `json:"shareRoots,omitempty"`
}
type server struct {
	root        *workspaceRoot
	name        string
	description string
	exposure    string
	rules       rules
	stateless   bool
	timeout     time.Duration
	remote      *remote
	cmd         *exec.Cmd
	in          io.WriteCloser
	out         *bufio.Scanner
	seq         atomic.Int64
	stdioSlot   chan struct{}
}
type binding struct {
	server *server
	name   string
}
type Set struct {
	inventory []ToolInfo
	exposure  map[string]string
	auto      *bool
	resources map[string]*server
	local     chat.Tools
	defs      []agent.Tool
	servers   []*server
	bindings  map[string]binding
}
type object = map[string]any

func Connect(ctx context.Context, local chat.Tools, file string) (*Set, error) {
	set := &Set{
		resources: map[string]*server{},
		local:     local,
		defs:      slices.Clone(local.Definitions()),
		bindings:  map[string]binding{},
	}
	if file == "" {
		return set, nil
	}
	servers, err := set.load(file)
	if err != nil {
		return nil, err
	}
	return set.connect(ctx, servers)
}

func (set *Set) load(file string) (map[string]config, error) {
	servers := map[string]config{}
	for _, path := range filepath.SplitList(file) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var cfg struct {
			MCPServers         map[string]config
			AutoEnableCodemode *bool
		}
		if err = json.Unmarshal(b, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if cfg.AutoEnableCodemode != nil {
			set.auto = cfg.AutoEnableCodemode
		}
		for name, spec := range cfg.MCPServers {
			spec.source = path
			if old, ok := servers[name]; ok && spec.Command == "" && spec.URL == "" {
				if spec.Enabled != nil {
					old.Enabled = spec.Enabled
				}
				if spec.Exposure != "" {
					old.Exposure = spec.Exposure
				}
				if spec.ToolExposure != nil {
					old.ToolExposure = spec.ToolExposure
				}
				spec = old
			}
			servers[name] = spec
		}
	}
	return servers, nil
}

func (set *Set) connect(ctx context.Context, servers map[string]config) (*Set, error) {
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
	if c.Protocol != "" && c.Protocol != "auto" && c.Protocol != statelessVersion {
		return fmt.Errorf("unsupported MCP protocol %q", c.Protocol)
	}
	if c.Timeout < 0 || c.Timeout > 86400 {
		return errors.New("invalid MCP timeout")
	}
	if c.Timeout == 0 {
		c.Timeout = 60
	}
	if !validExposure(c.Exposure) {
		return fmt.Errorf("unknown exposure %q", c.Exposure)
	}
	p := &server{
		name:        name,
		description: c.Description,
		rules:       c.ToolExposure,
		exposure:    c.Exposure,
		stateless:   c.Protocol == statelessVersion,
		timeout:     time.Duration(c.Timeout) * time.Second,
	}
	if c.ShareRoots == nil || *c.ShareRoots {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		p.root = localRoot(dir)
	}
	if c.URL != "" {
		if c.Command != "" {
			return errors.New("choose either command or url")
		}
		remote, err := newRemote(c)
		if err != nil {
			return err
		}
		p.remote = remote
		return s.initialize(ctx, name, p)
	}
	if c.Command == "" {
		return errors.New("expected a stdio command")
	}
	p.stdioSlot = make(chan struct{}, 1)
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
	p.cmd, p.in, p.out = cmd, in, bufio.NewScanner(out)
	p.out.Buffer(nil, 16<<20)
	return s.initialize(ctx, name, p)
}

func (s *Set) initialize(ctx context.Context, name string, p *server) error {
	s.servers = append(s.servers, p)
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	hello, err := p.handshake(ctx)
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
	seen := make(map[string]bool)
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
			if p.stateless && p.remote != nil {
				bindings, valid := toolHeaders(t.InputSchema)
				if !valid {
					continue
				}
				if len(bindings) > 0 {
					p.remote.toolHeaders[t.Name] = bindings
				}
			}
			key := clean.ReplaceAllString("mcp__"+name+"__"+t.Name, "_")
			if _, ok := s.bindings[key]; ok {
				return fmt.Errorf("duplicate tool %q", key)
			}
			mode := p.rules.mode(t.Name, p.exposure)
			if mode == "direct" && !declarable(t.InputSchema) {
				mode = "codemode"
			}
			s.inventory = append(s.inventory, ToolInfo{Name: t.Name, Exposure: mode})
			if mode == "hidden" {
				continue
			}
			if s.exposure == nil {
				s.exposure = map[string]string{}
			}
			s.exposure[key] = mode
			s.bindings[key] = binding{p, t.Name}
			s.defs = append(s.defs, agent.Tool{Name: key, Description: t.Description, Parameters: t.InputSchema})
		}
		if page.NextCursor == "" {
			return nil
		}
		if seen[page.NextCursor] {
			return errors.New("repeated tools cursor")
		}
		seen[page.NextCursor] = true
		params["cursor"] = page.NextCursor
	}
}

func (p *server) sendStdio(ctx context.Context, call *request, dst any) error {
	stop := context.AfterFunc(ctx, func() { _ = p.cmd.Process.Kill() })
	defer stop()
	enc := json.NewEncoder(p.in)
	if err := enc.Encode(call); err != nil {
		return err
	}
	for p.out.Scan() {
		var msg response
		if err := json.Unmarshal(p.out.Bytes(), &msg); err != nil {
			return err
		}
		if msg.ID != nil && msg.Method != "" {
			answer := p.answer(msg)
			if err := enc.Encode(answer); err != nil {
				return err
			}
			continue
		}
		if done, err := call.accept(ctx, msg, dst); done || err != nil {
			return err
		}
	}
	return errors.Join(io.ErrUnexpectedEOF, p.out.Err())
}

func (s *Set) Definitions() []agent.Tool { return s.defs }
