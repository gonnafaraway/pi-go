package config

import (
	"maps"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/usecase/model"
)

func (r Registry) DefaultChat(provider string) string {
	if id := r.Recommended(provider); id != "" {
		return id
	}
	id := providerPresets[provider].Model
	// Pi defers the Ultra fallback until its preferred model is available.
	if provider == "google-ai-ultra" {
		id = "gemini-helium"
	}
	if _, ok := r.LookupChat(provider, id); ok {
		return id
	}
	return ""
}

func (r Registry) initialModel() catalog.Selection {
	return model.Initial(r, slices.Sorted(maps.Keys(r.Custom)), slices.Sorted(maps.Keys(r.virtuals)))
}

func (r Registry) FirstChat(provider string) catalog.Selection {
	for m := range r.ChatModels(provider) {
		return catalog.Selection{Provider: provider, ID: m.ID}
	}
	return catalog.Selection{}
}

func (o *Options) chooseInitialProvider() {
	req := o.modelRequest()
	req.SelectDefault(o.API != "", o.Registry.initialModel)
	o.Provider, o.Model = req.Provider, req.Model
}
