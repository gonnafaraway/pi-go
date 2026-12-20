package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/codemode"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
	"github.com/gonnafaraway/pi-go/internal/api/service/toolsearch"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type runtimeResources struct {
	options  env.Options
	local    tools.Set
	servers  *mcp.Set
	hooks    *extensions.Set
	active   chat.Tools
	commands []resources.Command
	library  *resources.Index
}
type sessionRuntime struct {
	startup extensions.Loader
	ctx     context.Context
	base    env.Options
	stderr  io.Writer
	current *runtimeResources
}

func (r *sessionRuntime) commandNames() []string {
	names := make([]string, 0, len(r.current.commands))
	for _, cmd := range r.current.commands {
		names = append(names, cmd.Name)
	}
	return names
}

func (r *sessionRuntime) notify(kind string) {
	if r.current == nil || r.current.hooks == nil {
		return
	}
	for _, note := range r.current.hooks.Observe(r.ctx, agent.Event{Type: kind}) {
		_, _ = fmt.Fprintln(r.stderr, note)
	}
}

func (r *sessionRuntime) close() {
	if r.current != nil {
		r.notify("session_shutdown")
		r.current.servers.Close()
		r.current = nil
	}
}

func (r *sessionRuntime) load() error {
	o := r.base
	if err := loadPackages(r.ctx, &o, r.stderr); err != nil {
		return err
	}
	return r.loadPrepared(o)
}

func (r *sessionRuntime) loadPrepared(o env.Options) error {
	next, err := prepareRuntime(r.ctx, o, r.startup)
	if err != nil {
		return err
	}
	r.close()
	r.startup = nil
	r.current = next
	return nil
}

func (r *sessionRuntime) bind(c *chat.Chat, client *llm.Client) {
	c.SetObserver(nil)
	if r.current.hooks != nil {
		c.SetObserver(r.current.hooks.Observe)
		r.notify("session_start")
	}
	c.SetExpander(r.current.library.Expand)
	c.SetReload(func() ([]string, error) {
		if err := r.load(); err != nil {
			return nil, err
		}
		c.SetTools(r.current.active)
		client.System = r.current.options.System
		r.bind(c, client)
		return append([]string{}, r.current.options.ThemeFiles...), nil
	})
}

func prepareRuntime(
	ctx context.Context,
	o env.Options,
	loader extensions.Loader,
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
	local = local.WithShell(o.ShellPath, o.ShellCommandPrefix)
	if err != nil {
		return nil, err
	}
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
	set, err := mcp.Connect(ctx, local, o.MCP)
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
	if len(indirect) > 0 {
		o.System += set.DiscoveryPrompt()
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	o.System += "\nWorking directory: " + cwd
	if !o.NoContext {
		instructions, err := env.ContextFiles(o.AgentDir, cwd)
		if err != nil {
			return nil, err
		}
		o.System += instructions
	}
	o.System += "\n" + o.Append
	lib, err := resources.Load(o.Prompts, o.Skills, o.AgentDir)
	if err != nil {
		return nil, err
	}
	if !o.NoTools {
		o.System += lib.SkillPrompt()
	}
	var active chat.Tools = set
	var hooks *extensions.Set
	commands := lib.Commands()
	if len(o.Extensions) > 0 {
		ext, err := loader.Bind(ctx, set, o.Extensions, o.NoTools, o.Exclude, o.ToolAllowlist)
		if err != nil {
			return nil, err
		}
		active = ext
		hooks = ext
		commands = append(ext.Commands(), commands...)
	}
	if (enabled || auto) && !disabled && !o.NoTools {
		active = codemode.New(active)
	}
	if o.MCP != "" || search {
		allowSearch := !noSearch && !o.NoTools
		active = toolsearch.NewLive(active, set, search && allowSearch, allowSearch)
	}

	ready = true
	return &runtimeResources{
		options:  o,
		servers:  set,
		hooks:    hooks,
		active:   active,
		local:    local,
		commands: commands,
		library:  lib,
	}, nil
}
