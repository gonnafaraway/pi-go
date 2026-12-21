// Package mcp connects configured MCP servers over stdio or Streamable HTTP.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type config struct {
	registration               uint64
	auth                       AuthProvider
	OAuth                      oauthSettings
	callbacks                  callbacks
	literal                    bool
	source                     string
	override                   string
	sourceEntry, overrideEntry json.RawMessage
	Exposure, Description      string
	ToolExposure               rules `json:"toolExposure,omitempty"`
	Protocol                   string
	Timeout                    float64
	URL                        string
	Headers                    map[string]string
	Command, CWD               string
	Args                       []string
	Env                        map[string]string
	Enabled                    *bool
	ShareRoots                 *bool `json:"shareRoots,omitempty"`
}
type server struct {
	cancelStartup context.CancelFunc
	incoming      incomingRequests
	callbacks     callbacks
	events        *changeQueue
	listenChanges bool
	changed       chan struct{}
	listing       *listing
	stream        *stdioStream
	root          *workspaceRoot
	name          string
	description   string
	exposure      string
	rules         rules
	stateless     bool
	timeout       time.Duration
	remote        *remote
	cmd           *exec.Cmd
	in            io.WriteCloser

	seq       atomic.Int64
	stdioSlot chan struct{}
}
type binding struct {
	server *server
	name   string
}
type Set struct {
	closePending     func()
	mu               sync.RWMutex
	stop             context.CancelFunc
	watchers         sync.WaitGroup
	include, exclude []string
	inventory        []ToolInfo
	exposure         map[string]string
	auto             *bool
	resources        map[string]*server
	local            chat.Tools
	defs             []agent.Tool
	servers          []*server
	bindings         map[string]binding
}
type object = map[string]any

// Files separates trusted server configuration from the user's credential directory.
// Project files can define servers but never select where tokens are persisted.
type Files struct {
	Background  bool
	Registry    *agent.MCPRegistry
	Strict      bool
	Paths       string
	AgentDir    string
	ProjectFile string
}

func newToolSet(local chat.Tools) *Set {
	return &Set{
		resources: map[string]*server{},
		local:     local,
		defs:      slices.Clone(local.Definitions()),
		bindings:  map[string]binding{},
	}
}

func (files Files) Connect(ctx context.Context, local chat.Tools) (*Set, error) {
	set := newToolSet(local)
	if files.Paths == "" {
		return set, nil
	}
	servers, err := set.load(files)
	if err != nil {
		return nil, err
	}
	return set.connect(ctx, servers, nil)
}

func (set *Set) load(files Files) (map[string]config, error) {
	servers := map[string]config{}
	for _, path := range filepath.SplitList(files.Paths) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var cfg struct {
			MCPServers         map[string]json.RawMessage
			AutoEnableCodemode *bool
		}
		if err = json.Unmarshal(b, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if cfg.AutoEnableCodemode != nil {
			set.auto = cfg.AutoEnableCodemode
		}
		for name, raw := range cfg.MCPServers {
			var spec config
			if err := json.Unmarshal(raw, &spec); err != nil {
				return nil, fmt.Errorf("%s: server %q: %w", path, name, err)
			}
			spec.source = path
			spec.sourceEntry = raw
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
				old.override = path
				old.overrideEntry = raw
				spec = old
			}
			if files.AgentDir != "" && spec.canSignIn() {
				account, err := newAccount(files.AgentDir, name, spec)
				if err != nil {
					return nil, err
				}
				spec.auth = account.provider()
			}
			servers[name] = spec
		}
	}
	return servers, nil
}

func (set *Set) connect(ctx context.Context, servers map[string]config, failures map[string]string) (*Set, error) {
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		spec := servers[name]
		if spec.Enabled != nil && !*spec.Enabled {
			continue
		}
		if err := set.add(ctx, name, spec); err != nil {
			if failures != nil && ctx.Err() == nil {
				failures[name] = connectionState(err)
				continue
			}
			set.Close()
			return nil, fmt.Errorf("MCP server %q: %w", name, err)
		}
	}
	if len(set.resources) > 0 {
		set.addResources()
	}
	set.watch(ctx)
	return set, nil
}

func (s *Set) Close() {
	if s.closePending != nil {
		s.closePending()
		s.closePending = nil
	}
	if s.stop != nil {
		s.stop()
		s.watchers.Wait()
	}
	for _, p := range s.servers {
		p.close()
	}
	s.servers = nil
}

func (p *server) close() {
	if p.cancelStartup != nil {
		defer p.cancelStartup()
	}
	if p.remote != nil {
		p.remote.close()
		return
	}
	p.stream.stop()
	_ = p.in.Close()
	_ = p.cmd.Process.Kill()
	_ = p.stream.out.Close()
	<-p.stream.done
	_ = p.cmd.Wait()
}

func (s *Set) add(ctx context.Context, name string, c config) error {
	p, err := openServer(ctx, name, c, nil)
	if err != nil {
		return err
	}
	if err := s.initialize(ctx, name, p); err != nil {
		delete(s.resources, name)
		p.close()
		return err
	}
	s.servers = append(s.servers, p)
	return nil
}

func openServer(ctx context.Context, name string, c config, events *changeQueue) (*server, error) {
	if c.Protocol != "" && c.Protocol != "auto" && c.Protocol != statelessVersion {
		return nil, fmt.Errorf("unsupported MCP protocol %q", c.Protocol)
	}
	if c.Timeout < 0 || c.Timeout > 86400 {
		return nil, errors.New("invalid MCP timeout")
	}
	if c.Timeout == 0 {
		c.Timeout = 60
	}
	if !validExposure(c.Exposure) {
		return nil, fmt.Errorf("unknown exposure %q", c.Exposure)
	}
	p := &server{
		callbacks:   c.callbacks,
		changed:     make(chan struct{}, 1),
		events:      events,
		name:        name,
		description: c.Description,
		rules:       c.ToolExposure,
		exposure:    c.Exposure,
		stateless:   c.Protocol == statelessVersion,
		timeout:     time.Duration(c.Timeout * float64(time.Second)),
	}
	if c.ShareRoots == nil || *c.ShareRoots {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		p.root = localRoot(dir)
	}
	if c.URL == "" && (c.auth.Token != nil || c.auth.OnUnauthorized != nil) {
		return nil, errors.New("MCP authentication requires an HTTP server")
	}
	if c.URL != "" {
		if c.Command != "" {
			return nil, errors.New("choose either command or url")
		}
		remote, err := newRemote(c)
		if err != nil {
			return nil, err
		}
		p.remote = remote
		return p, nil
	}
	if c.Command == "" {
		return nil, errors.New("expected a stdio command")
	}
	p.stdioSlot = make(chan struct{}, 1)
	cmd := exec.CommandContext(ctx, c.Command, c.Args...)
	cmd.Dir = c.CWD
	cmd.Env = cmd.Environ()
	for key, value := range c.Env {
		if !c.literal {
			value = os.ExpandEnv(value)
		}
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	p.cmd, p.in = cmd, in
	p.startStream(ctx, out)
	return p, nil
}

func (s *Set) initialize(ctx context.Context, name string, p *server) error {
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
	var capability struct{ ListChanged bool }
	if raw := hello.Capabilities["tools"]; (p.stateless || p.remote != nil) && json.Unmarshal(raw, &capability) == nil {
		p.listenChanges = capability.ListChanged
	}
	data, err := p.listTools(ctx)
	if err != nil {
		return err
	}
	if err := s.merge(p, data); err != nil {
		return err
	}
	p.listing = data
	if p.remote != nil {
		p.remote.setToolHeaders(data.headers)
	}
	return nil
}

func (s *Set) Definitions() []agent.Tool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.defs[:len(s.defs):len(s.defs)]
}
