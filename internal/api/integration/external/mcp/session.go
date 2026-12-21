package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

// Session manages the servers of one chat. Between turns we apply changes
// from loaded extensions and user actions. File settings are read at startup
// and on explicit reload, never as a side effect of reconnecting.
type Session struct {
	pending         map[string]*pendingServer
	waited          bool
	scriptPublished bool
	registry        *agent.MCPRegistry
	revision        uint64
	Set             *Set
	ctx             context.Context
	dir             string
	projectFile     string
	specs           map[string]config
	failures        map[string]string
	credentials     map[string]credentialWatch
}

type ServerState struct {
	Temporary       bool
	Name            string
	State           string
	Tools           int
	Inventory       []ToolInfo
	Transport       string
	Exposure        string
	OAuth           bool
	ProjectOverride bool
	InProject       bool
}

func connectionState(err error) string {
	var need *signInRequiredError
	if errors.As(err, &need) {
		return "needs-auth"
	}
	return "error"
}

// OpenSession keeps working servers available when another needs sign-in.
// Invalid configuration still prevents startup.
func (files Files) OpenSession(ctx context.Context, local chat.Tools) (*Session, error) {
	set := newToolSet(local)
	specs, err := set.load(files)
	if err != nil {
		return nil, err
	}
	registered, revision := files.Registry.Snapshot(0)
	for _, registration := range registered {
		if configured(specs, registration.Name) {
			continue
		}
		spec, err := registeredConfig(registration, files.AgentDir)
		if err != nil {
			return nil, err
		}
		specs[registration.Name] = spec
	}
	s := &Session{
		registry:    files.Registry,
		revision:    revision,
		Set:         set,
		ctx:         ctx,
		dir:         files.AgentDir,
		projectFile: files.ProjectFile,
		specs:       specs,
		failures:    make(map[string]string),
	}
	if files.Background && !files.Strict {
		set.watch(ctx)
		s.startConnections()
		return s, nil
	}
	failures := s.failures
	if files.Strict {
		failures = nil
	}
	if _, err := set.connect(ctx, specs, failures); err != nil {
		return nil, err
	}
	s.watchCredentials(specs)
	return s, nil
}

// Servers reports the live inventory without starting additional processes.
func (s *Session) Servers() []ServerState {
	s.Set.mu.RLock()
	defer s.Set.mu.RUnlock()
	inventory := make(map[string][]ToolInfo)
	for _, p := range s.Set.servers {
		if p.listing != nil {
			inventory[p.name] = slices.Clone(p.listing.info)
		}
	}
	var rows []ServerState
	for _, name := range slices.Sorted(maps.Keys(s.specs)) {
		c := s.specs[name]
		state := s.failures[name]
		switch {
		case c.Enabled != nil && !*c.Enabled:
			state = "disabled"
		case state == "":
			state = "connected"
		}
		transport := "stdio"
		if c.URL != "" {
			transport = "HTTP"
		}
		rows = append(rows, ServerState{
			Name:            name,
			State:           state,
			Tools:           len(inventory[name]),
			Inventory:       inventory[name],
			Transport:       transport,
			Exposure:        rules(nil).mode("", c.Exposure),
			OAuth:           c.canSignIn(),
			ProjectOverride: s.canOverride(c),
			Temporary:       c.registration != 0,
			InProject:       s.projectFile != "" && (c.source == s.projectFile || c.override == s.projectFile),
		})
	}
	return rows
}

func (s *Session) Manage(ctx context.Context, action, name string, prompt LoginPrompt) error {
	c, ok := s.specs[name]
	if !ok || c.Enabled != nil && !*c.Enabled && action != "enable" && action != "enable-project" {
		return fmt.Errorf("unknown or disabled MCP server %q", name)
	}
	if strings.HasPrefix(action, "exposure:") {
		if s.pending[name] != nil {
			return errors.New("wait for the MCP server to connect before changing exposure")
		}
		return s.changeExposure(name, c, strings.TrimPrefix(action, "exposure:"))
	}
	switch action {
	case "disable", "enable", "disable-project", "enable-project":
		return s.setEnabled(name, c, strings.HasPrefix(action, "enable"), strings.HasSuffix(action, "-project"))
	case "login", "logout":
		if !c.canSignIn() {
			return errors.New("OAuth requires an HTTP server without an Authorization header")
		}
		a, err := newAccount(s.dir, name, c)
		if err != nil {
			return err
		}
		if action == "login" {
			if _, err := a.login(ctx, c, prompt); err != nil {
				return err
			}
		} else if err := a.update(ctx, func(state *oauthState) error { *state = oauthState{}; return nil }); err != nil {
			return err
		}
	case "reconnect":
	default:
		return fmt.Errorf("unknown MCP action %q", action)
	}

	err := s.reconnect(s.ctx, name, c)
	if action == "logout" && s.failures[name] == "needs-auth" {
		return nil
	}
	return err
}

// Replace only the named transport. Keep the Set identity used by extensions
// and rebuild its filtered catalog before resuming list-change subscriptions.
func (s *Session) reconnect(ctx context.Context, name string, c config) error {
	s.discardConnection(name)
	next := newToolSet(s.Set.local)
	var err error
	if c.Enabled == nil || *c.Enabled {
		err = next.add(ctx, name, c)
	}
	if ctx.Err() != nil {
		next.Close()
		return ctx.Err()
	}
	return s.install(name, c, next, err)
}

func (s *Session) install(name string, c config, next *Set, err error) error {
	current := s.Set
	current.stop()
	current.watchers.Wait()
	defer current.watch(s.ctx)
	peers := slices.Clone(next.servers)
	var old *server
	for _, p := range current.servers {
		if p.name == name {
			old = p
			continue
		}
		peers = append(peers, p)
		if current.resources[p.name] != nil {
			next.resources[p.name] = p
		}
	}
	slices.SortFunc(peers, func(a, b *server) int { return cmp.Compare(a.name, b.name) })
	current.mu.Lock()
	if conflict := current.rebuild(peers, len(next.resources) != 0); conflict != nil {
		current.mu.Unlock()
		next.Close()
		return conflict
	}
	current.servers, current.resources = peers, next.resources
	delete(s.failures, name)
	if err != nil {
		s.failures[name] = connectionState(err)
	}
	current.mu.Unlock()
	s.watchCredentials(map[string]config{name: c})
	if old != nil {
		old.close()
	}
	return err
}
