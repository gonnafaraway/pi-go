package config

import (
	"maps"
	"slices"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/usecase/model"
)

// Only immutable display and lookup fields are shared between invocations.
// Profiles, keys and availability always come from the current registry.
var bundledModels = sync.OnceValues(func() (model.Pool, error) {
	refs, err := catalog.ChatReferences()
	if err != nil {
		return nil, err
	}
	var models model.Pool
	for m := range refs {
		models = append(models, model.NewRef(m.Provider, m.ID, m.Name, m.Rank))
	}
	return models, nil
})

func (r Registry) Candidates(accept func(string) bool) (model.Pool, error) {
	refs, err := bundledModels()
	if err != nil {
		return nil, err
	}
	var models model.Pool
	personal := r.routerModels()
	overrides := make(map[[2]string]bool)
	for _, p := range slices.Sorted(maps.Keys(r.virtuals)) {
		if !accept(p) {
			continue
		}
		for _, m := range r.virtuals[p] {
			models = append(models, model.NewRef(p, m.ID, m.Name, m.Rank))
			overrides[[2]string{p, m.ID}] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(r.Custom)) {
		if !accept(p) {
			continue
		}
		for _, m := range r.Custom[p].Models {
			if (m.Type == "" || m.Type == "chat") && !overrides[[2]string{p, m.ID}] && personal.Allows(p, m.ID) {
				models = append(models, model.NewRef(p, m.ID, m.Name, m.Rank))
				overrides[[2]string{p, m.ID}] = true
			}
		}
	}
	remote := r.Remote.Snapshot()
	radiusRows, replaceRadius := r.radiusModels()
	if replaceRadius {
		if remote == nil {
			remote = make(map[string][]catalog.Model)
		}
		remote["radius"] = radiusRows
	}
	for _, p := range slices.Sorted(maps.Keys(remote)) {
		if !r.BuiltinEndpoint(p) || !accept(p) {
			continue
		}
		if _, ok := providerPresets[p]; !ok {
			continue
		}
		for _, m := range remote[p] {
			key := [2]string{p, m.ID}
			if m.Type == "chat" && !overrides[key] && personal.Allows(p, m.ID) {
				models = append(models, model.NewRef(p, m.ID, m.Name, m.Rank))
				overrides[key] = true
			}
		}
	}
	var provider string
	var include bool
	for _, m := range refs {
		if provider != m.Provider {
			provider = m.Provider
			include = accept(provider) && (provider != "radius" || !replaceRadius)
		}
		if include && !overrides[[2]string{provider, m.ID}] && personal.Allows(provider, m.ID) {
			models = append(models, m)
		}
	}
	r.applyModelNames(models)
	return models, nil
}
