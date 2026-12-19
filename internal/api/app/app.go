// Package app wires the CLI, model, tools and session repository.
package app

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/codemode"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
	"github.com/gonnafaraway/pi-go/internal/api/service/toolsearch"
	"github.com/gonnafaraway/pi-go/internal/api/transport/cli"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
	"github.com/gonnafaraway/pi-go/internal/api/transport/tui"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func splitCodemode(list string) (string, bool) {
	names := strings.Split(list, ",")
	for i, name := range names {
		names[i] = strings.TrimSpace(name)
	}
	enabled := slices.Contains(names, "codemode")
	return strings.Join(slices.DeleteFunc(names, func(name string) bool { return name == "codemode" }), ","), enabled
}

func splitMCP(list string) (string, bool, []string) {
	var names, patterns []string
	var search bool
	for _, name := range strings.Split(list, ",") {
		switch {
		case name == "tool_search":
			search = true
		case strings.HasPrefix(name, "mcp__"):
			patterns = append(patterns, name)
		default:
			names = append(names, name)
		}
	}
	return strings.Join(names, ","), search, patterns
}

func Run(ctx context.Context, argv []string, in *os.File, out, stderr io.Writer) error {
	if len(argv) > 0 && argv[0] == "mcp" {
		return mcpCommand(ctx, argv[1:], out)
	}
	if len(argv) > 0 && argv[0] == "auth" {
		return authCommand(ctx, argv[1:], in, out, stderr)
	}
	if handled, err := packages.Command(ctx, argv, out); handled {
		return err
	}
	var ask func(string) bool
	if tui.Interactive(in, out) {
		ask = func(dir string) bool {
			_, _ = fmt.Fprintf(stderr, "Trust %q for this run? Project settings and MCP servers can run commands. [y/N] ", dir)
			answer, _ := bufio.NewReader(in).ReadString('\n')
			return strings.EqualFold(strings.TrimSpace(answer), "y") || strings.EqualFold(strings.TrimSpace(answer), "yes")
		}
	}
	o, err := env.ParseWithTrust(argv, stderr, ask)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.Export != "" {
		log, err := session.Load(o.Export)
		if err != nil {
			return err
		}
		path, err := log.Export(o.Output)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, path)
		return err
	}
	if o.Version {
		_, _ = fmt.Fprintln(out, "pi-go 0.1.0")
		return nil
	}
	if o.List {
		rows, err := catalog.Search("chat", o.Query)
		if err != nil {
			return err
		}
		providers := env.Providers()
		for _, m := range rows {
			status := "catalog-only"
			if _, ok := providers[m.Provider]; ok {
				status = "configured-adapter"
			}
			if _, err = fmt.Fprintf(out, "%s\t%s\t%s\t%d\t%s\n", m.Provider, m.ID, m.API, m.ContextWindow, status); err != nil {
				return err
			}
		}
		if strings.Contains("ollama qwen2.5-coder", strings.ToLower(o.Query)) {
			_, _ = fmt.Fprintln(out, "ollama\tqwen2.5-coder\topenai-completions\t0\tlocal")
		}
		return nil
	}
	if o.Model == "" {
		return errors.New("specify --model")
	}
	if preset := env.Providers()[o.Provider]; o.BaseURL == preset.URL && preset.Key != "" && o.Key == "" && o.Token == nil {
		return fmt.Errorf("set %s or use --api-key", preset.Key)
	}
	names, enabled := splitCodemode(o.Tools)
	exclude, disabled := splitCodemode(o.Exclude)
	if err := loadPackages(ctx, &o, stderr); err != nil {
		return err
	}
	names, search, include := splitMCP(names)
	exclude, noSearch, omit := splitMCP(exclude)
	disabled = disabled || o.DisabledBuiltins["codemode"]
	noSearch = noSearch || o.DisabledBuiltins["tool-search"]
	local, err := tools.New(names, exclude)
	if err != nil {
		return err
	}
	if o.NoMCP || o.NoTools || o.DisabledBuiltins["mcp"] {
		o.MCP = ""
	}
	set, err := mcp.Connect(ctx, local, o.MCP)
	if err != nil {
		return err
	}
	defer set.Close()
	indirect, auto, find := set.Select(include, omit)
	if len(indirect) > 0 {
		o.System += set.DiscoveryPrompt()
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	o.System += "\nWorking directory: " + cwd
	if !o.NoContext {
		instructions, err := env.ContextFiles(o.AgentDir, cwd)
		if err != nil {
			return err
		}
		o.System += instructions
	}
	o.System += "\n" + o.Append
	client := llm.Client{
		Token:        o.Token,
		Headers:      o.Headers,
		Retry:        &llm.RetryControl{},
		DisableRetry: o.NoRetry,
		API:          o.API, Thinking: o.Thinking,
		HTTP:     &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		Provider: o.Provider, Model: o.Model, BaseURL: o.BaseURL, Key: o.Key, System: o.System,
	}
	lib, err := resources.Load(o.Prompts, o.Skills, o.AgentDir)
	if err != nil {
		return err
	}
	if !o.NoTools {
		client.System += lib.SkillPrompt()
	}
	var log *session.Log
	if o.Fork != "" {
		if o.Session != "" || o.NoSession || o.Continue {
			return errors.New("--fork conflicts with other session selectors")
		}
		source, loadErr := session.Load(o.Fork)
		if loadErr != nil {
			return loadErr
		}
		log, _, err = source.Fork("", true)
	} else {
		log, _, err = session.Open(o.Dir, o.Session, o.Continue, o.NoSession)
	}
	if err != nil {
		return err
	}
	if o.Name != "" {
		if err := log.Rename(o.Name); err != nil {
			return err
		}
	}
	var active chat.Tools = set
	var hooks *extensions.Set
	commands := lib.Commands()
	if len(o.Extensions) > 0 {
		ext, err := extensions.New(ctx, set, o.Extensions, o.NoTools, o.Exclude)
		if err != nil {
			return err
		}
		active = ext
		hooks = ext
		commands = append(ext.Commands(), commands...)
		notify := func(kind string) {
			for _, note := range ext.Observe(ctx, agent.Event{Type: kind}) {
				_, _ = fmt.Fprintln(stderr, note)
			}
		}
		notify("session_start")
		defer notify("session_shutdown")
	}
	if (enabled || auto) && !disabled && !o.NoTools {
		active = codemode.New(active)
	}
	if len(indirect) > 0 || search {
		active = toolsearch.New(active, indirect, (search || find) && !noSearch && !o.NoTools)
	}
	c := chat.New(&client, active, log, log.History())
	if o.Mode == "rpc" {
		c.SetSource("rpc")
	}
	if hooks != nil {
		c.SetObserver(hooks.Observe)
	}
	c.SetExpander(lib.Expand)
	control := newController(&client)
	control.registry = o.Registry
	control.scope = o.Scope
	c.ConfigureCompaction(o.ContextWindow, o.ReserveTokens, o.KeepTokens, o.AutoCompact)
	if o.Mode == "rpc" {
		return rpc.Serve(ctx, in, out, c, rpc.State{Bash: local.Bash, AbortRetry: client.Retry.Abort, Steering: o.Steering, FollowUp: o.FollowUp, Models: control, Commands: commands, Log: log, Thinking: o.Thinking, ID: log.ID, Path: log.Path, Provider: o.Provider, Model: o.Model})
	}
	if o.TUI == "fullscreen" && o.Mode == "text" && !o.Print && tui.Interactive(in, out) {
		return tui.Run(ctx, o, in, out, c, log, control)
	}
	return cli.Run(ctx, o, in, out, stderr, c, log.Path)
}
