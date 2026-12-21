package env

import (
	"fmt"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// ModelOfType resolves an identity in the host catalog. A classifier can
// share its ID with a chat model while using a different API and endpoint.
func (r Registry) ModelOfType(kind, provider, id string) (catalog.Model, bool) {
	if kind == "chat" {
		return r.LookupChat(provider, id)
	}
	if kind != "classifier" && kind != "image" {
		return catalog.Model{}, false
	}
	if provider == "radius" {
		if models, active := r.radiusModels(); active {
			for _, m := range models {
				if m.Type == kind && m.ID == id {
					return m, true
				}
			}
			return catalog.Model{}, false
		}
	}
	return catalog.LookupKind(kind, provider, id)
}

func (r Registry) ModelsOfType(kind, provider string) ([]catalog.Model, error) {
	if kind == "chat" {
		if provider != "" {
			return slices.Collect(r.ChatModels(provider)), nil
		}
		return r.SearchChats("")
	}
	if kind != "classifier" && kind != "image" {
		return nil, fmt.Errorf("unknown model type %q", kind)
	}
	rows, err := catalog.Search(kind, "")
	if err != nil {
		return nil, err
	}
	radius, active := r.radiusModels()
	rows = slices.DeleteFunc(rows, func(m catalog.Model) bool {
		return provider != "" && m.Provider != provider || active && m.Provider == "radius"
	})
	if active && (provider == "" || provider == "radius") {
		for _, m := range radius {
			if m.Type == kind {
				rows = append(rows, m)
			}
		}
	}
	return rows, nil
}

// ResolveTyped uses the profile's transport settings. It never accepts a
// caller-supplied URL, API, key or headers from a JS model object.
func (r Registry) ResolveTyped(kind, provider, id string) (Endpoint, error) {
	model, ok := r.ModelOfType(kind, provider, id)
	if !ok || (kind != "classifier" && kind != "image") {
		return Endpoint{}, fmt.Errorf("unknown %s model %q/%q", kind, provider, id)
	}
	base := r.Custom[provider].BaseURL
	if r.BuiltinEndpoint(provider) {
		base = model.BaseURL
		var err error
		switch provider {
		case "openrouter", "radius":
			_, base, err = r.ModelRoute(provider, "")
		case "cloudflare-workers-ai":
			base, err = cloudflareURL(base, r.keys[provider].Env)
		}
		if err != nil {
			return Endpoint{}, err
		}
	}
	return r.withAccess(provider, "", Endpoint{Model: id, API: model.API, URL: base, Headers: map[string]string{}})
}
