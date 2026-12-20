package app

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

var _ chat.ModelControl = (*controller)(nil)

type controller struct {
	agentDir       string
	explicitAccess bool
	fixedEndpoint  bool
	scope          []catalog.Selection
	registry       env.Registry
	client         *llm.Client
	initial        llm.Client
}

func newController(c *llm.Client) *controller { return &controller{client: c, initial: *c} }

func (c *controller) SetCycleChoices(choices []catalog.Selection) { c.scope = slices.Clone(choices) }

func (c *controller) setPrompt(prompt agent.PromptSections, model catalog.Model) {
	prompt.Model = modelSection(model)
	c.client.Instructions = prompt
	c.client.System = prompt.Text()
}

func (c *controller) SystemPrompt() string { return c.client.System }

func (c *controller) CycleChoices() []catalog.Selection { return slices.Clone(c.scope) }

func (c *controller) modelRoutes(provider string) bool {
	if provider == c.initial.Provider && c.fixedEndpoint {
		return false
	}
	custom := c.registry.Custom[provider]
	return env.ModelRoutes(provider) && custom.API == "" && c.registry.BuiltinEndpoint(provider)
}

func (c *controller) Available() []catalog.Model {
	first := c.initial
	models := []catalog.Model{c.describe(first.Provider, first.Model, first.API)}
	providers := env.Providers()
	for provider := range c.registry.Custom {
		providers[provider] = env.Provider{}
	}
	for _, name := range slices.Sorted(maps.Keys(providers)) {
		if name != first.Provider && !c.registry.Authenticated(name) {
			continue
		}
		models = c.appendProvider(models, name)
	}
	return models
}

func (c *controller) appendProvider(models []catalog.Model, name string) []catalog.Model {
	custom := c.registry.Custom[name]
	api := env.DefaultAPI(name)
	if custom.API != "" {
		api = custom.API
	}
	seen := make(map[string]bool, len(custom.Models)+1)
	if name == c.initial.Provider {
		seen[c.initial.Model] = true
		if c.fixedEndpoint {
			api = c.initial.API
		}
	}
	for _, m := range custom.Models {
		if m.ID == "" || (m.Type != "" && m.Type != "chat") || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		m.Provider = name
		if m.API == "" || (name == c.initial.Provider && c.fixedEndpoint) {
			m.API = api
		}
		m.Headers = nil
		models = append(models, m)
	}
	routeByModel := c.modelRoutes(name)
	for m := range c.registry.ProviderChats(name) {
		if seen[m.ID] {
			continue
		}
		if !routeByModel {
			m.API = api
		}
		models = append(models, m)
	}
	return models
}

func (c *controller) describe(provider, id, api string) catalog.Model {
	if m, ok := c.registry.Custom[provider].Chat(id); ok {
		m.Provider, m.API = provider, api
		m.Headers = nil
		return m
	}
	m, _ := c.registry.LookupChat(provider, id)
	m.Provider, m.ID, m.API = provider, id, api
	return m
}

func (c *controller) CurrentModel() catalog.Model {
	return c.describe(c.client.Provider, c.client.Model, c.client.API)
}

// Select never forwards credentials from a different provider or custom endpoint.
func (c *controller) Select(provider, id string) (catalog.Model, error) {
	if strings.TrimSpace(id) == "" {
		return catalog.Model{}, errors.New("missing model ID")
	}
	next := c.initial
	if provider != next.Provider {
		if !c.registry.Authenticated(provider) {
			return catalog.Model{}, errors.New("provider not configured")
		}
		endpoint, err := c.registry.Resolve(provider, id, "")
		if err != nil {
			return catalog.Model{}, err
		}
		next.Token = endpoint.Token
		next.Bedrock = endpoint.Bedrock
		next.API, next.BaseURL, next.Key, next.Headers = endpoint.API, endpoint.URL, endpoint.Key, endpoint.Headers
	} else if c.modelRoutes(provider) {
		api, base, err := c.registry.ModelRoute(provider, id)
		if err != nil {
			return catalog.Model{}, err
		}
		next.API, next.BaseURL = api, base
	}
	if provider == c.initial.Provider && !c.fixedEndpoint {
		custom := c.registry.Custom[provider]
		if custom.API != "" {
			next.API = custom.API
		} else if !c.modelRoutes(provider) && len(custom.Models) > 0 {
			next.API = env.DefaultAPI(provider)
		}
		if m, ok := custom.Chat(id); ok && m.API != "" {
			next.API = m.API
		}
	}
	next.SessionID = c.client.SessionID
	next.System = c.client.System
	next.Instructions = c.client.Instructions
	next.Provider, next.Model = provider, id
	next.Thinking = c.client.Thinking
	next.DisableRetry = c.client.DisableRetry
	model := c.describe(provider, id, next.API)
	*c.client = next
	if next.Instructions.Preamble != "" {
		c.setPrompt(next.Instructions, model)
	}
	return model, nil
}

func (c *controller) Levels() []string {
	if m, ok := c.registry.LookupChat(c.client.Provider, c.client.Model); ok {
		return m.ThinkingLevels()
	}
	return []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
}
func (c *controller) SetLevel(level string) { c.client.Thinking = level }
func (c *controller) SetRetry(enabled bool) { c.client.DisableRetry = !enabled }
