package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

// Session manages the servers of one interactive chat. Management actions run
// between turns. Use the configuration the user already trusted at startup.
// Only an explicit reload can introduce new commands, URLs or headers.
type Session struct {
	Set      *Set
	ctx      context.Context
	dir      string
	specs    map[string]config
	failures map[string]string
}

type ServerState struct {
	Name  string
	State string
	Tools int
	OAuth bool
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
	s := &Session{Set: set, ctx: ctx, dir: files.AgentDir, specs: specs, failures: make(map[string]string)}
	if _, err := set.connect(ctx, specs, s.failures); err != nil {
		return nil, err
	}
	return s, nil
}

// Servers reports the live inventory without starting additional processes.
func (s *Session) Servers() []ServerState {
	s.Set.mu.RLock()
	defer s.Set.mu.RUnlock()
	counts := make(map[string]int)
	for _, p := range s.Set.servers {
		if p.listing != nil {
			counts[p.name] = len(p.listing.info)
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
		rows = append(rows, ServerState{Name: name, State: state, Tools: counts[name], OAuth: c.canSignIn()})
	}
	return rows
}

func (s *Session) Manage(ctx context.Context, action, name string, prompt func(string) error) error {
	c, ok := s.specs[name]
	if !ok || c.Enabled != nil && !*c.Enabled {
		return fmt.Errorf("unknown or disabled MCP server %q", name)
	}
	switch action {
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

	err := s.reconnect(name, c)
	if action == "logout" && s.failures[name] == "needs-auth" {
		return nil
	}
	return err
}

// Replace only the named transport. Keep the Set identity used by extensions
// and rebuild its filtered catalog before resuming list-change subscriptions.
func (s *Session) reconnect(name string, c config) error {
	current := s.Set
	next := newToolSet(current.local)
	err := next.add(s.ctx, name, c)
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
	if old != nil {
		old.close()
	}
	return err
}
