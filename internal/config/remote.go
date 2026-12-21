package config

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/external/modelstore"
	"github.com/gonnafaraway/pi-go/internal/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/usecase/model"
)

// RefreshModels checks public metadata and the configured account catalogs.
func (r Registry) RefreshModels(ctx context.Context) error {
	return r.refreshModels(ctx, model.Priority(), false)
}

func (r Registry) RefreshModelsNow(ctx context.Context) error {
	return r.refreshModels(ctx, model.Priority(), true)
}

// DiscoverRadius runs before automatic selection, when an authenticated
// gateway may be the first usable provider. A pinned choice never waits on it.
func (o *Options) DiscoverRadius(ctx context.Context) error {
	r := o.Registry
	if o.Offline || o.Model != "" || o.Patterns != "" || o.Key != "" || o.API != "" || o.BaseURL != "" ||
		(o.Provider != "" && o.Provider != "radius") || !r.BuiltinEndpoint("radius") || !r.Authenticated("radius") {
		return nil
	}
	if o.Provider == "" {
		for _, p := range model.Priority() {
			if p == "radius" {
				break
			}
			if r.Authenticated(p) && r.DefaultChat(p) != "" {
				return nil
			}
		}
	}
	o.radiusDiscovered = true
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.refreshModels(ctx, []string{"radius"}, false)
}

// RefreshBackground skips the foreground request already made for this run.
func (o Options) RefreshBackground(ctx context.Context) error {
	providers := model.Priority()
	if o.radiusDiscovered {
		providers = slices.DeleteFunc(slices.Clone(providers), func(p string) bool { return p == "radius" })
	}
	return o.Registry.refreshModels(ctx, providers, false)
}

func (r Registry) refreshModels(ctx context.Context, candidates []string, force bool) error {
	if r.Remote == nil {
		return nil
	}
	var providers []string
	opts := modelstore.RefreshOptions{OpenRouter: r.routerProfile(), Force: force}
	var radiusErr error
	for _, p := range candidates {
		if !r.BuiltinEndpoint(p) || !r.Authenticated(p) {
			if p == "radius" {
				r.Remote.ClearRadiusDefault()
			}
			continue
		}
		if p == "radius" {
			endpoint, err := r.Resolve(p, providerPresets[p].Model, "")
			if err != nil {
				r.Remote.ClearRadiusDefault()
				radiusErr = err
				continue
			}
			opts.Radius = modelstore.RadiusProfile{
				Origin: strings.TrimSuffix(endpoint.URL, "/v1"),
				Key:    endpoint.Key,
				Token:  endpoint.Token,
			}
		}
		providers = append(providers, p)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return errors.Join(radiusErr, r.Remote.RefreshProfile(ctx, providers, opts))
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

// A custom Radius gateway has no bundled models. An empty successful
// catalog must also hide obsolete entries from search and selection.
func (r Registry) radiusModels() ([]catalog.Model, bool) {
	if !r.BuiltinEndpoint("radius") {
		return nil, false
	}
	origin, err := oauth.RadiusOrigin()
	if err != nil {
		return nil, true
	}
	if rows, ok := r.Remote.Radius(origin); ok {
		return rows, true
	}
	return nil, origin+"/v1" != providerPresets["radius"].URL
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
	if m, ok := r.virtual(provider, id); ok {
		return m, true
	}
	custom := r.Custom[provider]
	if m, ok := custom.Chat(id); ok && id != "" {
		var account modelstore.OpenRouterModels
		if provider == "openrouter" {
			account = r.routerModels()
		}
		return custom.chatModel(provider, m, account)
	}
	m, ok := r.lookupCatalogChat(provider, id)
	if !ok {
		return catalog.Model{}, false
	}
	return custom.model(m), true
}

func (r Registry) lookupCatalogChat(provider, id string) (catalog.Model, bool) {
	if provider == "radius" {
		if rows, active := r.radiusModels(); active {
			for _, m := range rows {
				if m.Type == "chat" && m.ID == id {
					return m, true
				}
			}
			return catalog.Model{}, false
		}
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
	rows := r.catalogChats(provider)
	custom, ok := r.Custom[provider]
	if !ok {
		return rows
	}
	return func(yield func(catalog.Model) bool) {
		for m := range rows {
			if !yield(custom.model(m)) {
				return
			}
		}
	}
}

func (r Registry) catalogChats(provider string) iter.Seq[catalog.Model] {
	if provider == "radius" {
		if rows, active := r.radiusModels(); active {
			return func(yield func(catalog.Model) bool) {
				for _, m := range rows {
					if m.Type == "chat" && !yield(m) {
						return
					}
				}
			}
		}
	}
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

// AllowsChat applies account restrictions to every selector, including
// custom models sharing an ID with a bundled model.
func (r Registry) AllowsChat(provider, id string) bool {
	return r.IsVirtual(provider, id) || provider != "openrouter" || r.routerModels().Allows(provider, id)
}

// ChatProviders returns distinct configured and bundled names in picker order.
func (r Registry) ChatProviders() []string {
	names := make([]string, 0, len(providerPresets)+len(r.Custom))
	for name := range providerPresets {
		names = append(names, name)
	}
	for name := range r.Custom {
		if _, exists := providerPresets[name]; !exists {
			names = append(names, name)
		}
	}
	for name := range r.virtuals {
		if r.virtualOnly(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (p CustomProvider) chatModel(
	provider string,
	m catalog.Model,
	account modelstore.OpenRouterModels,
) (catalog.Model, bool) {
	m.Provider, m.Type, m.Headers = provider, "chat", nil
	m, ok := account.Apply(m)
	if !ok {
		return catalog.Model{}, false
	}
	if m.API == "" {
		m.API = p.API
	}
	if m.API == "" {
		m.API = DefaultAPI(provider)
	}
	return p.ModelOverrides[m.ID].Apply(m), true
}

// ChatModels merges extension and profile entries ahead of catalog defaults.
func (r Registry) ChatModels(provider string) iter.Seq[catalog.Model] {
	return func(yield func(catalog.Model) bool) {
		custom := r.Custom[provider]
		seen := make(map[string]bool, len(custom.Models))
		for _, m := range r.virtuals[provider] {
			seen[m.ID] = true
			if !yield(m) {
				return
			}
		}
		var account modelstore.OpenRouterModels
		if provider == "openrouter" && len(custom.Models) > 0 {
			account = r.routerModels()
		}
		for _, m := range custom.Models {
			if m.ID == "" || (m.Type != "" && m.Type != "chat") || seen[m.ID] {
				continue
			}
			m, allowed := custom.chatModel(provider, m, account)
			if !allowed {
				continue
			}
			seen[m.ID] = true
			if !yield(m) {
				return
			}
		}
		api := custom.API
		if api == "" && (!ModelRoutes(provider) || !r.BuiltinEndpoint(provider)) {
			api = DefaultAPI(provider)
		}
		for m := range r.ProviderChats(provider) {
			if seen[m.ID] {
				continue
			}
			if api != "" {
				m.API = api
			}
			if !yield(m) {
				return
			}
		}
	}
}

func (r Registry) SearchChats(query string) ([]catalog.Model, error) {
	_, radius := r.radiusModels()
	if !radius && len(r.virtuals) == 0 && len(r.Custom) == 0 && len(r.Remote.Snapshot()) == 0 &&
		r.routerModels() == nil {
		return catalog.Search("chat", query)
	}
	var rows []catalog.Model
	words := strings.Fields(strings.ToLower(query))
	for _, p := range r.ChatProviders() {
		for m := range r.ChatModels(p) {
			label := strings.ToLower(p + "/" + m.ID + " " + m.Name)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(label, w) }) {
				rows = append(rows, m)
			}
		}
	}
	return rows, nil
}
