package app

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
)

type controller struct {
	client  *llm.Client
	initial llm.Client
}

func newController(c *llm.Client) *controller { return &controller{client: c, initial: *c} }

func (c *controller) Available() []rpc.Model {
	first := c.initial
	models := []rpc.Model{describe(first.Provider, first.Model, first.API)}
	rows, _ := catalog.Search("chat", "")
	providers := env.Providers()
	for _, name := range slices.Sorted(maps.Keys(providers)) {
		p := providers[name]
		if name != first.Provider && (p.Key == "" || os.Getenv(p.Key) == "") {
			continue
		}
		api := env.DefaultAPI(name)
		if name == first.Provider {
			api = first.API
		}
		for _, m := range rows {
			if m.Provider != name || name == first.Provider && m.ID == first.Model {
				continue
			}
			m.API = api
			models = append(models, m)
		}
	}
	return models
}

func describe(provider, id, api string) rpc.Model {
	m, _ := catalog.Lookup(provider, id)
	m.Provider, m.ID, m.API = provider, id, api
	return m
}

// Select never forwards credentials from a different provider or custom endpoint.
func (c *controller) Select(provider, id string) (rpc.Model, error) {
	if strings.TrimSpace(id) == "" {
		return rpc.Model{}, errors.New("missing model ID")
	}
	next := c.initial
	if provider != next.Provider {
		preset, ok := env.Providers()[provider]
		if !ok || preset.Key == "" || os.Getenv(preset.Key) == "" {
			return rpc.Model{}, errors.New("provider not configured")
		}
		next.API = env.DefaultAPI(provider)
		next.BaseURL, next.Key = preset.URL, os.Getenv(preset.Key)
	}
	next.Provider, next.Model = provider, id
	next.Thinking = c.client.Thinking
	next.DisableRetry = c.client.DisableRetry
	*c.client = next
	return describe(provider, id, next.API), nil
}
func (c *controller) Levels() []string {
	if c.client.API == "anthropic-messages" {
		return []string{"off"}
	}
	return []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
}
func (c *controller) SetLevel(level string) { c.client.Thinking = level }
func (c *controller) SetRetry(enabled bool) { c.client.DisableRetry = !enabled }
