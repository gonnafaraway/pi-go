package mcp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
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
	registry    *agent.MCPRegistry
	revision    uint64
	Set         *Set
	ctx         context.Context
	dir         string
	projectFile string
	specs       map[string]config
	failures    map[string]string
	pending     map[string][sha256.Size]byte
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
	failures := s.failures
	if files.Strict {
		failures = nil
	}
	if _, err := set.connect(ctx, specs, failures); err != nil {
		return nil, err
	}
	for name := range s.failures {
		s.rememberSignIn(name)
	}
	return s, nil
}

// tokenStamp reads only the server's tokens. Inspecting a legacy URL entry
// must not claim it, refresh it or rewrite the store.
func (s *Session) tokenStamp(name string) ([sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	a, err := newAccount(s.dir, name, s.specs[name])
	if err != nil {
		return zero, err
	}
	entries, err := a.read()
	if err != nil {
		return zero, err
	}
	raw := entries[a.key]
	if raw == nil {
		raw = entries[a.server]
	}
	if raw == nil {
		return zero, nil
	}
	state, err := a.decode(raw)
	if err != nil {
		return zero, err
	}
	if state.Tokens.Access == "" {
		return zero, nil
	}
	data, err := json.Marshal(state.Tokens)
	if err != nil {
		return zero, err
	}
	return sha256.Sum256(data), nil
}

func (s *Session) rememberSignIn(name string) {
	delete(s.pending, name)
	if s.failures[name] != "needs-auth" || !s.specs[name].canSignIn() {
		return
	}
	if s.pending == nil {
		s.pending = make(map[string][sha256.Size]byte)
	}
	s.pending[name], _ = s.tokenStamp(name)
}

// ReconnectSignedIn runs between turns. It never prompts for credentials
// and keeps unrelated servers and the trusted startup configuration intact.
func (s *Session) ReconnectSignedIn(ctx context.Context) bool {
	changed := false
	for _, name := range slices.Sorted(maps.Keys(s.pending)) {
		if ctx.Err() != nil {
			break
		}
		stamp, err := s.tokenStamp(name)
		if err != nil || stamp == s.pending[name] {
			continue
		}
		// Only a successful connection can add previously unavailable tools.
		if err := s.reconnect(ctx, name, s.specs[name]); err == nil {
			changed = true
		}
	}
	return changed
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
	current := s.Set
	next := newToolSet(current.local)
	var err error
	if c.Enabled == nil || *c.Enabled {
		err = next.add(ctx, name, c)
	}
	if ctx.Err() != nil {
		next.Close()
		return ctx.Err()
	}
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
	s.rememberSignIn(name)
	if old != nil {
		old.close()
	}
	return err
}
