package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

// sessionModel keeps the selection stable while a single request uses a
// separate physical client. The shared HTTP pool and retry control survive.
type sessionModel struct {
	*llm.Client
	control   *controller
	runtime   *sessionRuntime
	log       *session.Log
	attempted bool
	failed    *catalog.RouteContext
	last      catalog.Selection
}

func (m *sessionModel) SetJournal(j chat.Journal) {
	log, _ := j.(*session.Log)
	if m.log == log {
		return
	}
	m.log = log
	m.last = catalog.Selection{}
	if log != nil {
		log.SetVirtualLookup(m.control.IsVirtual)
	}
}

func (m *sessionModel) BeginTurn() {
	m.attempted = false
	m.failed = nil
}

func (m *sessionModel) ModelIdentity() (string, string, string) {
	if m.API == catalog.VirtualAPI && m.last.ID != "" {
		return m.last.Provider, m.last.ID, m.last.Thinking
	}
	return m.Client.ModelIdentity()
}

func (m *sessionModel) limits() catalog.Model {
	provider, id, _ := m.ModelIdentity()
	model, _ := m.control.lookup(provider, id)
	return model
}

func (m *sessionModel) ContextSize() int     { return m.limits().ContextWindow }
func (m *sessionModel) MaxOutputTokens() int { return m.limits().MaxTokens }

func (m *sessionModel) Stream(
	ctx context.Context,
	history []agent.Message,
	tools []agent.Tool,
	emit func(agent.Update),
) (agent.Message, error) {
	if m.API != catalog.VirtualAPI {
		m.last = catalog.Selection{}
		return m.Client.Stream(ctx, history, tools, emit)
	}
	reason := "continuation"
	if m.attempted {
		reason = "retry"
	} else if len(history) > 0 && history[len(history)-1].Role == "user" {
		reason = "user"
	}
	m.attempted = true
	client, err := m.route(ctx, history, reason)
	m.failed = nil
	if err != nil {
		return agent.Message{}, err
	}
	answer, err := client.Stream(ctx, history, tools, emit)
	answer.ThinkingLevel = client.Thinking
	if err != nil {
		failed := answer
		failed.Role, failed.API, failed.Provider, failed.Model = "assistant", client.API, client.Provider, client.Model
		failed.StopReason, failed.ErrorMessage = "error", err.Error()
		model, _ := m.control.lookup(client.Provider, client.Model)
		m.failed = &catalog.RouteContext{Model: model, Thinking: client.Thinking, Message: &failed}
	} else {
		m.last = catalog.Selection{Provider: client.Provider, ID: client.Model, Thinking: client.Thinking}
	}
	return answer, err
}

// Direct requests, including summaries, neither read nor advance router state.
func (m *sessionModel) Complete(
	ctx context.Context,
	history []agent.Message,
	tools []agent.Tool,
	delta func(string),
) (agent.Message, error) {
	if m.API != catalog.VirtualAPI {
		return m.Client.Complete(ctx, history, tools, delta)
	}
	client, err := m.route(ctx, history, "direct")
	if err != nil {
		return agent.Message{}, err
	}
	return client.Complete(ctx, history, tools, delta)
}

func (m *sessionModel) route(ctx context.Context, history []agent.Message, reason string) (llm.Client, error) {
	hooks := m.runtime.current.hooks
	if hooks == nil || !m.control.IsVirtual(m.Provider, m.Model) {
		return llm.Client{}, errors.New("virtual model is no longer registered")
	}
	if m.System != "" && !slices.ContainsFunc(history, func(msg agent.Message) bool { return msg.Role == "system" }) {
		history = append([]agent.Message{{Role: "system", Content: agent.Text(m.System)}}, history...)
	}
	req := catalog.RouteRequest{
		Model: m.control.CurrentModel(), Thinking: m.Thinking, Reason: reason,
		Messages: agent.WireMessages(history), Previous: m.control.previous(history),
	}
	if reason == "retry" {
		req.Failed = m.failed
	}
	if m.log != nil && reason != "direct" {
		if err := m.log.SaveModel(m.Provider, m.Model, m.Thinking); err != nil {
			return llm.Client{}, err
		}
		req.State = m.log.VirtualState(m.Provider, m.Model)
	}
	route, err := hooks.Route(ctx, req)
	if err != nil {
		return llm.Client{}, fmt.Errorf("route %s/%s: %w", m.Provider, m.Model, err)
	}
	if err := ctx.Err(); err != nil {
		return llm.Client{}, err
	}
	client, err := m.control.physical(route)
	if err != nil {
		return llm.Client{}, err
	}
	if m.log != nil && reason != "direct" && len(route.State) > 0 {
		if err := m.log.SaveVirtualState(m.Provider, m.Model, route.State); err != nil {
			return llm.Client{}, err
		}
	}
	return client, nil
}
