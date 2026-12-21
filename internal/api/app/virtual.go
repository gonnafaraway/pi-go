package app

import (
	"fmt"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
)

func (c *controller) lookup(provider, id string) (catalog.Model, bool) {
	m, ok := c.registry.LookupChat(provider, id)
	m.Headers = nil
	return m, ok
}

func (c *controller) publishVirtualModels(models []catalog.Model) error {
	if err := c.registry.RegisterVirtualModels(models); err != nil {
		return err
	}
	c.client.Lookup = c.registry.LookupChat
	c.initial.Lookup = c.registry.LookupChat
	return nil
}

func (c *controller) previous(messages []agent.Message) *catalog.RouteContext {
	for _, msg := range slices.Backward(messages) {
		if msg.Role != "assistant" || msg.StopReason == "error" || msg.StopReason == "aborted" {
			continue
		}
		if model, ok := c.lookup(msg.Provider, msg.Model); ok && model.API != catalog.VirtualAPI {
			return &catalog.RouteContext{Model: model, Thinking: msg.ThinkingLevel}
		}
		break
	}
	return nil
}

func (c *controller) physical(route catalog.Route) (llm.Client, error) {
	provider, id := route.Model.Provider, route.Model.ID
	model, ok := c.lookup(provider, id)
	if id == "" || provider == "" || !ok || model.API == catalog.VirtualAPI {
		return llm.Client{}, fmt.Errorf("expected a registered physical model, got %q/%q", provider, id)
	}
	if !c.registry.Authenticated(provider) {
		return llm.Client{}, fmt.Errorf("no credentials for routed provider %q", provider)
	}
	endpoint, err := c.registry.Resolve(provider, id, "")
	if err != nil {
		return llm.Client{}, err
	}
	if !slices.Contains([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, route.Thinking) {
		return llm.Client{}, fmt.Errorf("invalid routed thinking level %q", route.Thinking)
	}
	next := *c.client
	next.Provider, next.Model = provider, id
	next.API, next.BaseURL = endpoint.API, endpoint.URL
	next.Key, next.Headers, next.Token, next.Bedrock = endpoint.Key, endpoint.Headers, endpoint.Token, endpoint.Bedrock
	next.Thinking = catalog.ClampLevel(model.ThinkingLevels(), route.Thinking)
	if next.Instructions.Preamble != "" {
		next.Instructions.Model = modelSection(model)
		next.System = next.Instructions.Text()
	}
	return next, nil
}
