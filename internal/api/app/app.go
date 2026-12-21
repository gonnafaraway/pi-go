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
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/transport/cli"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
	"github.com/gonnafaraway/pi-go/internal/api/transport/tui"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
	"github.com/gonnafaraway/pi-go/internal/version"
)

func Run(ctx context.Context, argv []string, in *os.File, out, stderr io.Writer) error {
	argv, err := agentDirArgs(argv)
	if err != nil {
		return err
	}
	if len(argv) > 0 {
		switch argv[0] {
		case "mcp":
			return mcpCommand(ctx, argv[1:], in, out)
		case "auth":
			return authCommand(ctx, argv[1:], in, out, stderr)
		case "update":
			return updateCommand(ctx, argv[1:], out, stderr)
		}
	}
	if handled, err := packages.Command(ctx, argv, out); handled {
		return err
	}
	startup := newExtensionLoader()
	var inputs packageInputs
	register := func(o *env.Options) error {
		inputs = packageInputs{extensions: o.Extensions, prompts: o.Prompts, skills: o.Skills}
		if err := registerProviders(ctx, o, stderr, startup); err != nil {
			return err
		}
		if err := o.DiscoverRadius(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, _ = fmt.Fprintln(stderr, "Model catalog:", err)
		}
		return nil
	}
	o, err := env.ParseWithProviders(
		argv,
		stderr,
		projectTrust(ctx, stderr, trustPrompt(in, out, stderr), startup, tui.StartupUI(in, out)),
		register,
	)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case o.Export != "":
		return exportSession(o, out)
	case o.Version:
		_, err := fmt.Fprintln(out, "pi-go", version.Current())
		return err
	case o.List:
		return listModels(ctx, o, out, stderr, startup)
	case o.Model == "":
		return errors.New("specify --model")
	}
	fullscreen := o.TUI == "fullscreen" && o.Mode == "text" && !o.Print && tui.Interactive(in, out)
	missingKey := requiresLogin(
		o.Registry,
		o.Provider,
		o.BaseURL,
		o.Key,
		o.Token != nil || o.Bedrock.UseCredentialChain,
	) &&
		(!o.FixedEndpoint || o.BaseURL == env.Providers()[o.Provider].URL)
	if missingKey {
		if !fullscreen {
			return fmt.Errorf("set %s or use --api-key", env.Providers()[o.Provider].Key)
		}
		o.Token = loginRequired
	}
	runtime := &sessionRuntime{ctx: ctx, base: o, stderr: stderr, interactive: fullscreen}
	runtime.base.Extensions, runtime.base.Prompts, runtime.base.Skills = inputs.extensions, inputs.prompts, inputs.skills
	if err = runtime.loadPrepared(ctx, o, startup); err != nil {
		return err
	}
	defer runtime.close()
	return runtime.run(in, out, fullscreen)
}

func trustPrompt(in *os.File, out, stderr io.Writer) func(string) bool {
	if !tui.Interactive(in, out) {
		return nil
	}
	return func(dir string) bool {
		_, _ = fmt.Fprintf(
			stderr,
			"Trust %q for this run? Project settings and MCP servers can run commands. [y/N] ",
			dir,
		)
		answer, _ := bufio.NewReader(in).ReadString('\n')
		answer = strings.TrimSpace(answer)
		return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
	}
}

func exportSession(o env.Options, out io.Writer) error {
	log, err := session.Load(o.Export)
	if err != nil {
		return err
	}
	path, err := log.ExportBranch(o.Output)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, path)
	return err
}

func listModels(ctx context.Context, o env.Options, out, stderr io.Writer, startup extensions.Loader) error {
	dir, err := packages.AgentDir(o.AgentDir)
	if err != nil {
		return err
	}
	registry, err := env.LoadRegistry(dir)
	if err != nil {
		return err
	}
	if len(o.Extensions) > 0 {
		o.AgentDir = dir
		o.ResourceDirs = []string{dir}
		o.Registry = registry
		if err := registerProviders(ctx, &o, stderr, startup); err != nil {
			return err
		}
		registry = o.Registry
	}
	if !o.Offline {
		if err := registry.RefreshModels(ctx); err != nil {
			_, _ = fmt.Fprintln(stderr, "Model catalog:", err)
		}
	}
	rows, err := registry.SearchChats(o.Query)
	if err != nil {
		return err
	}
	for _, m := range rows {
		status := "catalog-only"
		if registry.Has(m.Provider) {
			status = "configured-adapter"
		}
		if _, err = fmt.Fprintf(
			out,
			"%s\t%s\t%s\t%d\t%s\n",
			m.Provider,
			m.ID,
			m.API,
			m.ContextWindow,
			status,
		); err != nil {
			return err
		}
	}
	if strings.Contains("ollama qwen2.5-coder", strings.ToLower(o.Query)) {
		_, _ = fmt.Fprintln(out, "ollama\tqwen2.5-coder\topenai-completions\t0\tlocal")
	}
	return nil
}

func (r *sessionRuntime) run(in *os.File, out io.Writer, fullscreen bool) error {
	ctx, stderr := r.ctx, r.stderr
	o := r.current.options
	if o.Verbose {
		_, _ = fmt.Fprintf(
			stderr,
			"Loaded %d tools, %d commands, %d extensions and %d theme files\n",
			len(r.current.active.Definitions()),
			len(r.current.commands),
			len(o.Extensions),
			len(o.ThemeFiles),
		)
	}
	if fullscreen && !o.Offline && !o.FixedEndpoint {
		refreshCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); _ = o.RefreshBackground(refreshCtx) }()
		defer func() { cancel(); <-done }()
	}

	client := newClient(o)
	defer client.Socket.Close()
	log, err := openLog(ctx, o, fullscreen)
	if err != nil {
		return err
	}
	control := newController(client)
	control.registry = o.Registry
	model := &sessionModel{Client: client, control: control, runtime: r}
	c := chat.New(model, r.current.active, log, log.History())
	c.SetBlockImages(o.BlockImages)
	if err = c.SetTurnLimit(o.MaxTurns); err != nil {
		return err
	}
	if o.Mode == "rpc" {
		c.SetSource("rpc")
	}
	control.agentDir = o.AgentDir
	control.explicitAccess = o.ExplicitAccess
	control.fixedEndpoint = o.FixedEndpoint
	control.SetCycleChoices(o.Scope)
	if fullscreen || o.Mode == "rpc" {
		// These transports deliver session_start once their dialog reader is ready.
		r.bindSession(c, control)
	} else {
		r.bind(c, control)
	}
	saved := log.Selection()
	choice := chat.RestoreSelection(
		control,
		saved,
		catalog.Selection{Provider: o.Provider, ID: o.Model, Thinking: o.Thinking},
		o.ExplicitModel,
		o.ExplicitThinking,
	)
	o.Provider, o.Model, o.Thinking = choice.Provider, choice.ID, choice.Thinking
	if o.Mode == "rpc" {
		c.SetInitialSystem(func() agent.PromptSections { return client.Instructions })
	}
	if o.Mode == "rpc" || (o.ExplicitModel && control.IsVirtual(saved.Provider, saved.ID)) {
		if err := log.SaveModel(o.Provider, o.Model, o.Thinking); err != nil {
			return err
		}
	} else if !o.Resume && o.Thinking != "" && (o.ExplicitThinking || o.Thinking != "off") {
		if err = log.SaveThinking(o.Thinking); err != nil {
			return err
		}
	}
	c.ConfigureCompaction(o.ContextWindow, o.ReserveTokens, o.KeepTokens, o.AutoCompact)
	c.SetTokenLimits(func() (int, int) {
		provider, id, _ := model.ModelIdentity()
		return o.CompactionTokens(provider, id)
	})
	if o.Mode == "rpc" {
		return rpc.Serve(
			ctx,
			in,
			out,
			c,
			rpc.State{
				ImagePolicy: o.ImagePolicy,
				Bash:        r.current.local.StreamBash,
				AbortRetry:  client.Retry.Abort,
				Steering:    o.Steering,
				FollowUp:    o.FollowUp,
				Models:      control,
				Commands:    r.Commands,
				Log:         log,
				Thinking:    o.Thinking,
				ID:          log.ID,
				Path:        log.Path,
				Provider:    o.Provider,
				Model:       o.Model,
			},
		)
	}
	if fullscreen {
		return tui.Run(ctx, o, in, out, c, log, control, r.current.local.Shell, r)
	}
	return cli.Run(ctx, o, in, out, stderr, c, log.Path)
}

func newClient(o env.Options) *llm.Client {
	return &llm.Client{
		Socket: new(llm.CodexSession), Transport: o.Transport,
		HTTPIdleTimeout: o.HTTPIdleTimeout, WebSocketConnectTimeout: o.WebSocketConnectTimeout,
		Lookup:  o.Registry.LookupChat,
		Bedrock: o.Bedrock,
		Token:   o.Token,
		Headers: o.Headers,
		Retry:   &llm.RetryControl{},
		Policy: &llm.RetryPolicy{
			MaxRetries:      o.Retry.MaxRetries,
			BaseDelay:       time.Duration(o.Retry.BaseDelayMS) * time.Millisecond,
			MaxAgentDelay:   time.Duration(o.Retry.MaxAgentDelayMS) * time.Millisecond,
			ProviderRetries: o.Retry.Provider.MaxRetries,
			MaxRetryDelay:   time.Duration(o.Retry.Provider.MaxRetryDelayMS) * time.Millisecond,
		},
		DisableRetry:    o.NoRetry,
		API:             o.API,
		Thinking:        o.Thinking,
		ThinkingBudgets: o.ThinkingBudgets,
		HTTP: &http.Client{
			Timeout:       time.Duration(o.Retry.Provider.TimeoutMS) * time.Millisecond,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Provider: o.Provider,
		Model:    o.Model,
		BaseURL:  o.BaseURL,
		Key:      o.Key,
	}
}

func openLog(ctx context.Context, o env.Options, fullscreen bool) (*session.Log, error) {
	var err error
	if o.Resume {
		if o.NoSession || o.Continue || o.Session != "" || o.Fork != "" || o.Name != "" {
			return nil, errors.New("--resume conflicts with other session selectors or --name")
		}
		if !fullscreen {
			return nil, errors.New("--resume needs an interactive fullscreen terminal")
		}
	}
	var log *session.Log
	if o.Fork != "" {
		if o.Session != "" || o.NoSession || o.Continue {
			return nil, errors.New("--fork conflicts with other session selectors")
		}
		log, err = session.ForkFrom(ctx, o.Dir, o.Fork, o.SessionID)
	} else if o.SessionID != "" {
		log, err = session.OpenID(ctx, o.Dir, o.SessionID, o.NoSession)
	} else {
		if o.Session != "" && !o.NoSession {
			o.Session, err = session.Resolve(ctx, o.Dir, o.Session)
			if err != nil {
				return nil, err
			}
		}
		log, _, err = session.Open(o.Dir, o.Session, o.Continue, o.NoSession || o.Resume)
	}
	if err != nil {
		return nil, err
	}
	if o.Name != "" {
		if err := log.Rename(o.Name); err != nil {
			return nil, err
		}
	}
	return log, nil
}
