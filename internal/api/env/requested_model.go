package env

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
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

// resolveRequested keeps direct endpoints independent of named providers and
// their stored credentials. A model ID on a private server may be arbitrary.
func (o *Options) resolveRequested() (string, error) {
	if o.Model == "" {
		return "", nil
	}
	if o.BaseURL != "" {
		if o.Provider == "" {
			if p, m, ok := strings.Cut(o.Model, "/"); ok && o.Registry.Has(p) {
				o.Provider, o.Model = p, m
			}
		}
		return o.customModel(o.Model), nil
	}
	if o.Key != "" && o.Provider == "" {
		// Never forward a key intended for a named provider to a gateway
		// that happens to expose the same qualified name as a raw model ID.
		o.Provider = o.Registry.qualifiedProvider(o.Model)
	}
	pool, err := o.Registry.modelPool(
		func(p string) bool { return o.Provider == "" || strings.EqualFold(o.Provider, p) },
	)
	if err != nil {
		return "", err
	}
	usable := o.Registry.Authenticated
	if o.Key != "" {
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
		o.Provider, o.Model = matches[0].provider, matches[0].id
		return level, nil
	default:
		var names []string
		for _, m := range matches {
			names = append(names, m.provider+"/"+m.id)
		}
		slices.Sort(names)
		return "", fmt.Errorf(
			"model %q is ambiguous across providers: %s. Use --provider or provider/model",
			text,
			strings.Join(names, ", "),
		)
	}
}

func (r Registry) qualifiedProvider(text string) string {
	for i := strings.LastIndexByte(text, '/'); i > 0; i = strings.LastIndexByte(text[:i], '/') {
		prefix := strings.TrimSpace(text[:i])
		if r.Has(prefix) {
			return prefix
		}
		if p := strings.ToLower(prefix); r.Has(p) {
			return p
		}
	}
	return ""
}

func (o *Options) customModel(text string) string {
	o.Model = text
	if o.ExplicitThinking {
		return ""
	}
	var level string
	o.Model, level = splitLevel(text)
	return level
}
