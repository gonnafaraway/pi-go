package coding

import (
	"context"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

func (r *Runtime) StartBackground() func() {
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
	if r.interactive && !o.Offline && !o.FixedEndpoint {
		refreshCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); _ = o.RefreshBackground(refreshCtx) }()
		return func() { cancel(); <-done }
	}

	return func() {}
}

type Conversation struct {
	Chat    *chat.Chat
	Models  *Controller
	Options config.Options
	Local   tools.Set
}

func (r *Runtime) NewConversation(client *llm.Client, log *session.Log) (*Conversation, error) {
	o := r.current.options
	control := newController(client)
	control.registry = o.Registry
	model := &sessionModel{Client: client, control: control, runtime: r}
	c := chat.New(model, r.current.active, log, log.History())
	c.SetBlockImages(o.BlockImages)
	if err := c.SetTurnLimit(o.MaxTurns); err != nil {
		return nil, err
	}
	if o.Mode == "rpc" {
		c.SetSource("rpc")
	}
	control.agentDir = o.AgentDir
	control.explicitAccess = o.ExplicitAccess
	control.fixedEndpoint = o.FixedEndpoint
	control.SetCycleChoices(o.Scope)
	if r.interactive || o.Mode == "rpc" {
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
			return nil, err
		}
	} else if !o.Resume && o.Thinking != "" && (o.ExplicitThinking || o.Thinking != "off") {
		if err := log.SaveThinking(o.Thinking); err != nil {
			return nil, err
		}
	}
	c.ConfigureCompaction(o.ContextWindow, o.ReserveTokens, o.KeepTokens, o.AutoCompact)
	c.SetTokenLimits(func() (int, int) {
		provider, id, _ := model.ModelIdentity()
		return o.CompactionTokens(provider, id)
	})

	return &Conversation{Chat: c, Models: control, Options: o, Local: r.current.local}, nil
}

func (r *Runtime) Options() config.Options { return r.current.options }
