package env

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/modelstore"
)

// RefreshModels checks pi.dev for public metadata. Only OpenRouter receives
// its own credential when fetching account-specific availability.
func (r Registry) RefreshModels(ctx context.Context) error {
	return r.refreshModels(ctx, false)
}

func (r Registry) RefreshModelsNow(ctx context.Context) error {
	return r.refreshModels(ctx, true)
}

func (r Registry) refreshModels(ctx context.Context, force bool) error {
	if r.Remote == nil {
		return nil
	}
	var providers []string
	for _, p := range providerPriority {
		if p != "radius" && r.BuiltinEndpoint(p) && r.Authenticated(p) {
			providers = append(providers, p)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return r.Remote.RefreshProfile(ctx, providers, r.routerProfile(), force)
}

// BuiltinEndpoint recognizes only destinations allowed to receive a
// provider's environment or OAuth credentials for catalog operations.
func (r Registry) BuiltinEndpoint(provider string) bool {
	base := r.Custom[provider].BaseURL
	if provider != "openrouter" {
		return base == ""
	}
	_, ok := modelstore.RouterEndpoint(base)
	return ok
}

func (r Registry) routerProfile() modelstore.RouterProfile {
	return modelstore.NewRouterProfile(r.Custom["openrouter"].BaseURL, r.routerKey())
}

func (r Registry) routerKey() string {
	const provider = "openrouter"
	custom := r.Custom[provider]
	if !r.BuiltinEndpoint(provider) {
		return ""
	}
	cred := r.keys[provider]
	switch {
	case cred.Type == "oauth":
		return cred.Access
	case cred.Type == "api_key" && cred.Key != "":
		key, _ := expandValue(cred.Key)
		return key
	case custom.APIKey != "":
		key, _ := expandValue(custom.APIKey)
		return key
	default:
		return providerPresets[provider].envKey()
	}
}

func (r Registry) routerModels() modelstore.OpenRouterModels {
	return r.Remote.OpenRouter(r.routerProfile())
}

func remoteChat(m catalog.Model, base catalog.Model) catalog.Model {
	m.API = base.API
	if m.API == "" {
		m.API = DefaultAPI(m.Provider)
	}
	m.BaseURL = base.BaseURL
	m.Headers = base.Headers
	return m
}

// LookupChat overlays provider metadata without changing trusted routing.
func (r Registry) LookupChat(provider, id string) (catalog.Model, bool) {
	if m, ok := r.Custom[provider].Chat(id); ok && id != "" {
		m.Provider = provider
		m.Headers = nil
		return m, true
	}
	base, ok := catalog.Lookup(provider, id)
	if r.BuiltinEndpoint(provider) {
		if m, found := r.Remote.Lookup(provider, "chat", id); found {
			base, ok = remoteChat(m, base), true
		}
	}
	if ok && provider == "openrouter" {
		return r.routerModels().Apply(base)
	}
	return base, ok
}

// ProviderChats preserves the order of the embedded list and appends new IDs.
func (r Registry) ProviderChats(provider string) iter.Seq[catalog.Model] {
	rows := r.providerChats(provider)
	if provider != "openrouter" {
		return rows
	}
	models := r.routerModels()
	if models == nil {
		return rows
	}
	return func(yield func(catalog.Model) bool) {
		for row := range rows {
			if m, ok := models.Apply(row); ok && !yield(m) {
				return
			}
		}
	}
}

func (r Registry) providerChats(provider string) iter.Seq[catalog.Model] {
	return func(yield func(catalog.Model) bool) {
		var rows []catalog.Model
		if r.BuiltinEndpoint(provider) {
			rows = r.Remote.Snapshot()[provider]
		}
		if len(rows) == 0 {
			catalog.ProviderChats(provider)(yield)
			return
		}
		extra := make(map[string]catalog.Model, len(rows))
		for _, m := range rows {
			if m.Type == "chat" {
				extra[m.ID] = m
			}
		}
		for base := range catalog.ProviderChats(provider) {
			if overlay, ok := extra[base.ID]; ok {
				base = remoteChat(overlay, base)
				delete(extra, base.ID)
			}
			if !yield(base) {
				return
			}
		}
		for _, m := range rows {
			if _, ok := extra[m.ID]; ok && m.Type == "chat" && !yield(remoteChat(m, catalog.Model{})) {
				return
			}
		}
	}
}

func (r Registry) chatsWithOverrides(provider string) iter.Seq[catalog.Model] {
	return func(yield func(catalog.Model) bool) {
		custom := r.Custom[provider]
		seen := map[string]bool{}
		for _, m := range custom.Models {
			if m.ID == "" || (m.Type != "" && m.Type != "chat") || seen[m.ID] {
				continue
			}
			m.Provider, m.Type, m.Headers = provider, "chat", nil
			if m.API == "" {
				m.API = custom.API
			}
			if m.API == "" {
				m.API = DefaultAPI(provider)
			}
			seen[m.ID] = true
			if !yield(m) {
				return
			}
		}
		for m := range r.ProviderChats(provider) {
			if !seen[m.ID] && !yield(m) {
				return
			}
		}
	}
}

func (r Registry) SearchChats(query string) ([]catalog.Model, error) {
	if len(r.Custom) == 0 && len(r.Remote.Snapshot()) == 0 && r.routerModels() == nil {
		return catalog.Search("chat", query)
	}
	var rows []catalog.Model
	words := strings.Fields(strings.ToLower(query))
	providers := maps.Clone(providerPresets)
	for id := range r.Custom {
		providers[id] = Provider{}
	}
	for _, p := range slices.Sorted(maps.Keys(providers)) {
		for m := range r.chatsWithOverrides(p) {
			label := strings.ToLower(p + "/" + m.ID + " " + m.Name)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(label, w) }) {
				rows = append(rows, m)
			}
		}
	}
	return rows, nil
}
