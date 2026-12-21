package env

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type modelRef struct {
	provider, id      string
	short, full, name string
	rank              int
}

func reference(provider, id, name string, rank int) *modelRef {
	return &modelRef{
		provider: provider, id: id, rank: rank, short: strings.ToLower(id),
		full: strings.ToLower(provider + "/" + id), name: strings.ToLower(name),
	}
}

type modelPool []*modelRef

// Only immutable display and lookup fields are shared between invocations.
// Profiles, keys and availability always come from the current registry.
var bundledModels = sync.OnceValues(func() (modelPool, error) {
	refs, err := catalog.ChatReferences()
	if err != nil {
		return nil, err
	}
	var models modelPool
	for m := range refs {
		models = append(models, reference(m.Provider, m.ID, m.Name, m.Rank))
	}
	return models, nil
})

func (r Registry) modelPool(accept func(string) bool) (modelPool, error) {
	refs, err := bundledModels()
	if err != nil {
		return nil, err
	}
	var models modelPool
	personal := r.routerModels()
	overrides := make(map[[2]string]bool)
	for _, p := range slices.Sorted(maps.Keys(r.virtuals)) {
		if !accept(p) {
			continue
		}
		for _, m := range r.virtuals[p] {
			models = append(models, reference(p, m.ID, m.Name, m.Rank))
			overrides[[2]string{p, m.ID}] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(r.Custom)) {
		if !accept(p) {
			continue
		}
		for _, m := range r.Custom[p].Models {
			if (m.Type == "" || m.Type == "chat") && !overrides[[2]string{p, m.ID}] && personal.Allows(p, m.ID) {
				models = append(models, reference(p, m.ID, m.Name, m.Rank))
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
				models = append(models, reference(p, m.ID, m.Name, m.Rank))
				overrides[key] = true
			}
		}
	}
	var provider string
	var include bool
	for _, m := range refs {
		if provider != m.provider {
			provider = m.provider
			include = accept(provider) && (provider != "radius" || !replaceRadius)
		}
		if include && !overrides[[2]string{provider, m.id}] && personal.Allows(provider, m.id) {
			models = append(models, m)
		}
	}
	r.applyModelNames(models)
	return models, nil
}

// Provider IDs can themselves contain slashes, e.g. a local server's URL.
func (pool modelPool) split(text string) (string, string) {
	for i := strings.LastIndexByte(text, '/'); i > 0; i = strings.LastIndexByte(text[:i], '/') {
		prefix := strings.TrimSpace(text[:i])
		for _, m := range pool {
			if strings.EqualFold(m.provider, prefix) {
				return m.provider, strings.TrimSpace(text[i+1:])
			}
		}
	}
	return "", ""
}

var datedModel = regexp.MustCompile(`-[0-9]{8}$`)

func preferred(a, b *modelRef) bool {
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	ad, bd := datedModel.MatchString(a.id), datedModel.MatchString(b.id)
	if ad != bd {
		return !ad
	}
	return a.short > b.short
}

func (pool modelPool) partial(text, provider string) modelPool {
	var matches modelPool
	for _, m := range pool {
		if provider != "" && m.provider != provider {
			continue
		}
		if strings.Contains(m.short, text) || strings.Contains(m.name, text) {
			matches = append(matches, m)
		}
	}
	return matches
}

func (pool modelPool) best() modelPool {
	var result modelPool
	for _, m := range pool {
		if len(result) == 0 || preferred(m, result[0]) {
			result = append(result[:0], m)
		} else if m.id == result[0].id {
			result = append(result, m)
		}
	}
	return result
}

func (pool modelPool) configured(usable func(string) bool) modelPool {
	if len(pool) < 2 {
		return pool
	}
	var matches modelPool
	for _, m := range pool {
		if usable(m.provider) {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 {
		return pool
	}
	return matches
}

// A gateway may serve "provider/id" as a literal model ID. Prefer the
// named provider when it can serve the request, then usable literal IDs.
func (pool modelPool) lookup(text string, partial bool, usable func(string) bool) modelPool {
	if text == "" {
		return nil
	}
	text = strings.ToLower(text)
	provider, id := pool.split(text)
	var named, raw modelPool
	for _, m := range pool {
		if m.short == text {
			raw = append(raw, m)
		}
		if m.provider == provider && m.short == id && len(named) == 0 {
			named = modelPool{m}
		}
	}
	if provider != "" && len(named) == 0 {
		for _, m := range raw {
			if m.provider == provider {
				named = modelPool{m}
				break
			}
		}
		if len(named) == 0 && partial && id != "" {
			named = pool.partial(id, provider).best()
		}
	}
	if len(named) > 0 {
		if len(raw) == 0 || usable(provider) {
			return named
		}
		var alternatives modelPool
		for _, m := range raw {
			if m.provider != provider && usable(m.provider) {
				alternatives = append(alternatives, m)
			}
		}
		if len(alternatives) > 0 {
			return alternatives
		}
		return named
	}
	if len(raw) > 0 {
		return raw.configured(usable)
	}
	if partial {
		return pool.partial(text, "").configured(usable).best()
	}
	return nil
}

func (pool modelPool) glob(pattern string) (modelPool, error) {
	pattern = strings.ToLower(pattern)
	var matches modelPool
	for _, m := range pool {
		full, err := doublestar.Match(pattern, m.full)
		if err != nil {
			return nil, fmt.Errorf("invalid model pattern %q: %w", pattern, err)
		}
		short, _ := doublestar.Match(pattern, m.short)
		if full || short {
			matches = append(matches, m)
		}
	}
	return matches, nil
}
