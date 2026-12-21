package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/codemode"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
	"github.com/gonnafaraway/pi-go/internal/api/service/toolsearch"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type runtimeResources struct {
	baseLibrary  *resources.Index
	themes       []string
	mcpSession   *mcp.Session
	refreshTools func()
	prompt       agent.PromptSections
	options      env.Options
	local        tools.Set
	servers      *mcp.Set
	hooks        *extensions.Set
	active       chat.Tools
	commands     []resources.Command
	library      *resources.Index
}
type sessionRuntime struct {
	interactive bool
	ctx         context.Context
	base        env.Options
	stderr      io.Writer
	current     *runtimeResources
}

func (r *sessionRuntime) CommandNames() []string {
	names := make([]string, 0, len(r.current.commands))
	for _, cmd := range r.current.commands {
		names = append(names, cmd.Name)
	}
	return names
}

func (r *sessionRuntime) sessionEvent(ctx context.Context, event chat.SessionEvent) chat.SessionDecision {
	if r.current == nil || r.current.hooks == nil {
		return chat.SessionDecision{}
	}
	decision, notes := r.current.hooks.SessionEvent(ctx, event)
	for _, note := range notes {
		_, _ = fmt.Fprintln(r.stderr, note)
	}
	return decision
}

func (r *sessionRuntime) close() {
	r.shutdown(r.ctx, "quit")
}

func (r *sessionRuntime) shutdown(ctx context.Context, reason string) {
	if r.current != nil {
		r.sessionEvent(ctx, chat.SessionEvent{Type: "session_shutdown", Reason: reason})
		r.current.servers.Close()
		r.current = nil
	}
}

func newExtensionLoader() extensions.Loader {
	loader := extensions.NewLoader()
	loader.Servers.Validate = mcp.ValidateRegistration
	return loader
}

func (r *sessionRuntime) load(ctx context.Context) error {
	o := r.base
	registry, err := env.LoadRegistry(o.AgentDir)
	if err != nil {
		return err
	}
	o.Registry = registry
	loader := newExtensionLoader()
	if err := registerProviders(ctx, &o, r.stderr, loader); err != nil {
		return err
	}
	return r.loadPrepared(ctx, o, loader)
}

func (r *sessionRuntime) loadPrepared(ctx context.Context, o env.Options, loader extensions.Loader) error {
	next, err := prepareRuntime(r.ctx, o, loader, r.interactive)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		next.servers.Close()
		return err
	}
	r.shutdown(ctx, "reload")
	r.current = next
	return nil
}

func (r *sessionRuntime) bind(c *chat.Chat, control *controller) {
	r.bindSession(c, control)
	c.StartSession(r.ctx, "startup", "")
}

func (r *sessionRuntime) bindSession(c *chat.Chat, control *controller) {
	if hooks := r.current.hooks; hooks != nil {
		hooks.BindModels(control, control.publishVirtualModels)
	}
	control.mcpControl = mcpControl{session: r.current.mcpSession, refresh: func() {
		r.current.refreshTools()
		c.SetTools(r.current.active)
		control.setPrompt(r.current.prompt, control.CurrentModel())
	}}
	control.setPrompt(r.current.prompt, control.CurrentModel())
	c.SetSessionHandler(nil)
	c.SetObserver(nil)
	if r.current.hooks != nil || r.current.mcpSession != nil {
		c.SetObserver(func(ctx context.Context, event agent.Event) []string {
			var notes []string
			if r.current.hooks != nil {
				notes = r.current.hooks.Observe(ctx, event)
			}
			if session := r.current.mcpSession; session != nil && ctx.Err() == nil {
				changed, err := syncMCP(ctx, session, event.Type)
				if err != nil {
					notes = append(notes, err.Error())
				}
				if event.Type == "message_end" {
					changed = session.WaitForCalls(ctx, event.Message) || changed
				}
				if changed {
					control.refresh()
				}
			}
			return notes
		})
	}
	if r.current.hooks != nil && r.current.hooks.HasSessionEvents() {
		c.SetSessionHandler(func(ctx context.Context, event chat.SessionEvent) chat.SessionDecision {
			decision := r.sessionEvent(ctx, event)
			if event.Type == "session_start" {
				changed := r.discoverResources(ctx, c, event.Reason)
				if session := r.current.mcpSession; session != nil {
					registered, err := session.SyncRegistered()
					if err != nil {
						_, _ = fmt.Fprintln(r.stderr, err)
					}
					changed = changed || registered
				}
				if changed {
					control.refresh()
				}
			}
			return decision
		})
	}
	c.SetExpander(r.current.library.Expand)
	c.SetReload(func(ctx context.Context) error {
		if err := r.load(ctx); err != nil {
			return err
		}
		control.registry = r.current.options.Registry
		control.client.Lookup = control.registry.LookupChat
		control.initial.Lookup = control.registry.LookupChat
		c.SetTools(r.current.active)
		r.bindSession(c, control)
		c.StartSession(ctx, "reload", "")
		return nil
	})
}

// A stream or a group of parallel tools retains its original transport
// until it finishes. Serial tools can see changes made by a preceding call.
func syncMCP(ctx context.Context, session *mcp.Session, event string) (bool, error) {
	switch event {
	case "agent_start":
		changed, err := session.SyncRegistered()
		ready, timedOut := session.WaitStartup(ctx, 10*time.Second)
		if timedOut {
			err = errors.Join(
				err,
				errors.New("MCP servers are still connecting. Tools will appear as servers become ready"),
			)
		}
		return ready || changed, err
	case "turn_start":
		changed, err := session.SyncRegistered()
		return session.SyncCredentials(ctx) || changed, err
	case "message_start", "message_end", "tool_execution_end", "turn_end", "agent_end", "agent_settled":
		changed, err := session.SyncRegistered()
		return session.PollStartup() || changed, err
	default:
		return false, nil
	}
}

func prepareRuntime(
	ctx context.Context,
	o env.Options,
	loader extensions.Loader,
	interactive bool,
) (*runtimeResources, error) {
	names, exclude := strings.Split(o.Tools, ","), strings.Split(o.Exclude, ",")
	enabled, disabled := agent.MatchTool(names, "codemode"), agent.MatchTool(exclude, "codemode")
	search, noSearch := agent.MatchTool(names, "tool_search"), agent.MatchTool(exclude, "tool_search")
	var include []string
	for _, entry := range o.ToolAllowlist {
		if strings.HasPrefix(entry, "mcp__") {
			include = o.ToolAllowlist
			break
		}
	}
	if o.ToolAllowlist != nil {
		disabled = disabled || !enabled
		noSearch = noSearch || !search
	}
	if o.ToolAllowlist != nil && len(o.ToolAllowlist) == 0 {
		o.NoMCP = true
	}
	disabled = disabled || o.DisabledBuiltins["codemode"]
	noSearch = noSearch || o.DisabledBuiltins["tool-search"]
	local, err := tools.Select(names, exclude)
	if err != nil {
		return nil, err
	}
	local = local.WithShell(o.ShellPath, o.ShellCommandPrefix).WithImagePolicy(o.ImagePolicy)
	if o.NoMCP || o.NoTools || o.DisabledBuiltins["mcp"] {
		o.MCP = ""
	}
	if !o.ExplicitMCP && !o.NoMCP && !o.NoTools && !o.DisabledBuiltins["mcp"] {
		var paths []string
		for _, dir := range o.ResourceDirs {
			path := filepath.Join(dir, "mcp.json")
			if _, err := os.Stat(path); err == nil {
				paths = append(paths, path)
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		o.MCP = strings.Join(paths, string(os.PathListSeparator))
	}
	files := mcp.Files{Paths: o.MCP, AgentDir: o.AgentDir, Background: interactive}
	if !o.ExplicitMCP && slices.Contains(o.ResourceDirs, ".pi") {
		files.ProjectFile = filepath.Join(".pi", "mcp.json")
	}
	var set *mcp.Set
	var session *mcp.Session
	if len(o.Extensions) > 0 && !o.NoMCP && !o.NoTools && !o.DisabledBuiltins["mcp"] {
		files.Registry = loader.Servers
		files.Strict = !interactive
	}
	if (interactive && o.MCP != "") || files.Registry != nil {
		session, err = files.OpenSession(ctx, local)
		if err == nil {
			set = session.Set
		}
	} else {
		set, err = files.Connect(ctx, local)
	}
	if err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			set.Close()
		}
	}()
	indirect, auto, _ := set.Select(include, exclude)
	var instructions string
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	if !o.NoContext {
		instructions, err = env.ContextFiles(o.AgentDir, cwd)
		if err != nil {
			return nil, err
		}
	}
	lib, err := resources.Load(o.Prompts, o.Skills, o.AgentDir)
	if err != nil {
		return nil, err
	}
	var base chat.Tools = set
	var hooks *extensions.Set
	commands := lib.Commands()
	if len(o.Extensions) > 0 {
		ext, err := loader.Bind(ctx, set, o.Extensions, o.NoTools, o.Exclude, o.ToolAllowlist)
		if err != nil {
			return nil, err
		}
		base = ext
		hooks = ext
		commands = append(ext.Commands(), commands...)
	}
	loaded := &runtimeResources{
		baseLibrary: lib, themes: o.ThemeFiles,
		options: o, servers: set, hooks: hooks, local: local, commands: commands, library: lib, mcpSession: session,
	}
	bindTools := func(indirect map[string]string, auto bool) {
		active := base
		var discovery string
		pending, script, pendingSearch := session.Discovery()
		if len(indirect) > 0 || len(pending) > 0 {
			discovery = set.DiscoveryPrompt(pending...)
		}
		auto = auto || script
		if (enabled || auto) && !disabled && !o.NoTools {
			active = codemode.NewLive(active, session.ResolveScript)
		}
		if o.MCP != "" || search || (files.Registry != nil && len(files.Registry.List()) != 0) {
			allowSearch := !noSearch && !o.NoTools
			active = toolsearch.NewLive(active, set, (search || pendingSearch) && allowSearch, allowSearch)
		}
		loaded.active = active
		loaded.prompt = buildPrompt(o, active.Definitions(), cwd, instructions, loaded.library.SkillPrompt(), discovery)
	}
	bindTools(indirect, auto)
	loaded.refreshTools = func() {
		indirect, auto, _ := set.Select(include, exclude)
		bindTools(indirect, auto)
	}
	ready = true
	return loaded, nil
}
