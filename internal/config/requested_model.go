package config

import (
	"fmt"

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

func (o *Options) routeComplex() error {
	if o.ComplexModel == "" || o.ExplicitModel {
		return nil
	}
	if _, ok := o.Registry.LookupChat(
		o.Provider,
		o.ComplexModel,
	); !ok ||
		o.Registry.IsVirtual(o.Provider, o.ComplexModel) {
		return fmt.Errorf("unknown direct model %q for %s", o.ComplexModel, o.Provider)
	}
	if len(o.Scope) > 0 {
		return fmt.Errorf("--complex-model conflicts with a model scope")
	}
	if model.LargePrompt(o.Prompt, len(o.Images)) {
		o.Model = o.ComplexModel
	}
	return nil
}
