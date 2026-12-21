package model

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
)

// Catalog supplies candidates and availability without exposing any credentials.
type Catalog interface {
	Has(string) bool
	Authenticated(string) bool
	Candidates(func(string) bool) (Pool, error)
}

type Request struct {
	Registry                                        Catalog
	Provider, Model, Thinking, Patterns             string
	Scope                                           []catalog.Selection
	ExplicitThinking, ExplicitModel, ScopedThinking bool
	HasEndpoint, HasKey                             bool
}

// ResolveRequested keeps direct endpoints independent of named providers and
// their stored credentials. A model ID on a private server may be arbitrary.
func (o *Request) ResolveRequested() (string, error) {
	if o.Model == "" {
		return "", nil
	}
	if o.HasEndpoint {
		if o.Provider == "" {
			if p, id := qualifiedProvider(o.Registry, o.Model); p != "" {
				o.Provider, o.Model = p, id
			}
		}
		return o.customModel(o.Model), nil
	}
	if o.HasKey && o.Provider == "" {
		// Never forward a key intended for a named provider to a gateway
		// that happens to expose the same qualified name as a raw model ID.
		o.Provider, _ = qualifiedProvider(o.Registry, o.Model)
	}
	pool, err := o.Registry.Candidates(
		func(p string) bool { return o.Provider == "" || strings.EqualFold(o.Provider, p) },
	)
	if err != nil {
		return "", err
	}
	usable := o.Registry.Authenticated
	if o.HasKey {
		usable = func(string) bool { return false }
	}
	text := strings.TrimSpace(o.Model)
	matches := pool.lookup(text, true, usable)
	var level string
	if len(matches) == 0 {
		base, thinking := splitLevel(text)
		if thinking != "" {
			matches = pool.lookup(base, true, usable)
			level = thinking
		}
	}
	switch len(matches) {
	case 0:
		// Keep suffixes in custom IDs when --thinking is explicit.
		if provider, model := pool.split(text); provider != "" {
			o.Provider, text = provider, model
		} else if p, m, ok := strings.Cut(text, "/"); ok && (o.Provider == "" || o.Provider == p) && o.Registry.Has(p) {
			o.Provider, text = p, m
		}
		if o.Provider == "" {
			return "", fmt.Errorf("model %q not found, use --provider or provider/model", text)
		}
		return o.customModel(text), nil
	case 1:
		o.Provider, o.Model = matches[0].Provider, matches[0].ID
		return level, nil
	default:
		var names []string
		for _, m := range matches {
			names = append(names, m.Provider+"/"+m.ID)
		}
		slices.Sort(names)
		return "", fmt.Errorf(
			"model %q is ambiguous across providers: %s. Use --provider or provider/model",
			text,
			strings.Join(names, ", "),
		)
	}
}

func qualifiedProvider(r Catalog, text string) (string, string) {
	for i := strings.LastIndexByte(text, '/'); i > 0; i = strings.LastIndexByte(text[:i], '/') {
		prefix := strings.TrimSpace(text[:i])
		if r.Has(prefix) {
			return prefix, strings.TrimSpace(text[i+1:])
		}
		if p := strings.ToLower(prefix); r.Has(p) {
			return p, strings.TrimSpace(text[i+1:])
		}
	}
	return "", ""
}

func (o *Request) customModel(text string) string {
	o.Model = text
	if o.ExplicitThinking {
		return ""
	}
	var level string
	o.Model, level = splitLevel(text)
	return level
}
