package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
)

func (c *controller) FindModel(kind, provider, id string) (catalog.Model, bool) {
	return c.registry.ModelOfType(kind, provider, id)
}

func (c *controller) HasConfiguredAuth(provider string) bool {
	return c.registry.Authenticated(provider) || c.explicitAccess && c.initial.Provider == provider
}

func (c *controller) ListModels(kind, provider string, available bool) ([]catalog.Model, error) {
	if kind == "chat" && available {
		rows := c.Available()
		return slices.DeleteFunc(
			rows,
			func(m catalog.Model) bool { return provider != "" && m.Provider != provider },
		), nil
	}
	rows, err := c.registry.ModelsOfType(kind, provider)
	if err != nil || !available {
		return rows, err
	}
	return slices.DeleteFunc(rows, func(m catalog.Model) bool { return !c.registry.Authenticated(m.Provider) }), nil
}

// Keep access resolution on the Go side of the extension boundary. Neither a
// selected chat model nor caller-supplied transport options grant access.
func (c *controller) RequestModel(ctx context.Context, req extensions.ModelRequest) (any, error) {
	endpoint, err := c.registry.ResolveTyped(req.Kind, req.Provider, req.ID)
	if err != nil {
		return nil, err
	}
	client := llm.Client{
		Policy: c.client.Policy, DisableRetry: c.client.DisableRetry,
		HTTP: c.client.HTTP, Provider: req.Provider, Model: req.ID, API: endpoint.API,
		BaseURL: endpoint.URL, Key: endpoint.Key, Headers: endpoint.Headers, Token: endpoint.Token,
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	switch req.Kind {
	case "classifier":
		var input llm.ClassifierContext
		var opts llm.ClassifierOptions
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return nil, err
		}
		if len(req.Options) > 0 {
			if err := json.Unmarshal(req.Options, &opts); err != nil {
				return nil, err
			}
		}
		// Pi returns failures as structured results so a router can choose a fallback.
		response, _ := client.Classify(ctx, input, opts)
		return response, nil
	case "image":
		var input struct {
			Input []agent.Block `json:"input"`
		}
		var opts llm.ImagesOptions
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return nil, err
		}
		if len(req.Options) > 0 {
			if err := json.Unmarshal(req.Options, &opts); err != nil {
				return nil, err
			}
		}
		response, _ := client.GenerateImages(ctx, input.Input, opts)
		return response, nil
	default:
		return nil, fmt.Errorf("unknown model operation %q", req.Kind)
	}
}
