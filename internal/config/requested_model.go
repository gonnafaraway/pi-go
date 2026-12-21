package config

import (
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/usecase/model"
)

// ResolveModel applies CLI matching and ambiguity rules without loading project configuration.
func (r Registry) ResolveModel(provider, model string) (catalog.Selection, error) {
	o := Options{Provider: provider, Model: model, Registry: r}
	level, err := o.resolveRequested()
	if err != nil {
		return catalog.Selection{}, err
	}
	return catalog.Selection{Provider: o.Provider, ID: o.Model, Thinking: level}, nil
}

func (o *Options) modelRequest() model.Request {
	return model.Request{
		Registry:         o.Registry,
		Provider:         o.Provider,
		Model:            o.Model,
		Thinking:         o.Thinking,
		Patterns:         o.Patterns,
		Scope:            o.Scope,
		ExplicitThinking: o.ExplicitThinking,
		ExplicitModel:    o.ExplicitModel,
		ScopedThinking:   o.scopedThinking,
		HasEndpoint:      o.BaseURL != "",
		HasKey:           o.Key != "",
	}
}

func (o *Options) resolveRequested() (string, error) {
	req := o.modelRequest()
	level, err := req.ResolveRequested()
	o.Provider, o.Model = req.Provider, req.Model
	return level, err
}
