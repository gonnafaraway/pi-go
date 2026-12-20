package env

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// RefreshModels only contacts the public metadata service for configured
// built-ins. Custom provider names and credentials stay local.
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
		if p != "radius" && r.Custom[p].BaseURL == "" && r.Authenticated(p) {
			providers = append(providers, p)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if force {
		return r.Remote.RefreshNow(ctx, providers)
	}
	return r.Remote.Refresh(ctx, providers)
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
	base, ok := catalog.Lookup(provider, id)
	if r.Custom[provider].BaseURL == "" {
		if m, found := r.Remote.Lookup(provider, "chat", id); found {
			return remoteChat(m, base), true
		}
	}
	return base, ok
}

// ProviderChats preserves the order of the embedded list and appends new IDs.
func (r Registry) ProviderChats(provider string) iter.Seq[catalog.Model] {
	return func(yield func(catalog.Model) bool) {
		var rows []catalog.Model
		if r.Custom[provider].BaseURL == "" {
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

func (r Registry) SearchChats(query string) ([]catalog.Model, error) {
	if len(r.Remote.Snapshot()) == 0 {
		return catalog.Search("chat", query)
	}
	var rows []catalog.Model
	words := strings.Fields(strings.ToLower(query))
	for _, p := range slices.Sorted(maps.Keys(providerPresets)) {
		for m := range r.ProviderChats(p) {
			label := strings.ToLower(p + "/" + m.ID + " " + m.Name)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(label, w) }) {
				rows = append(rows, m)
			}
		}
	}
	return rows, nil
}
