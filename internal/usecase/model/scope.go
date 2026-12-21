package model

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
)

type Matcher func(pattern, name string) (bool, error)

func splitLevel(pattern string) (string, string) {
	if i := strings.LastIndexByte(pattern, ':'); i > 0 {
		switch level := pattern[i+1:]; level {
		case "off", "minimal", "low", "medium", "high", "xhigh", "max":
			return pattern[:i], level
		}
	}
	return pattern, ""
}

func (pool Pool) scopeMatches(pattern string, w io.Writer, match Matcher) (Pool, string, error) {
	usable := func(string) bool { return true }
	if strings.ContainsAny(pattern, "*?[") {
		base, level := splitLevel(pattern)
		if matches := pool.lookup(base, false, usable); len(matches) > 0 {
			return matches, level, nil
		}
		matches, err := pool.glob(base, match)
		return matches, level, err
	}
	var level, invalid string
	for text := pattern; text != ""; {
		if matches := pool.lookup(text, true, usable); len(matches) > 0 {
			if invalid != "" {
				_, _ = fmt.Fprintf(
					w,
					"Invalid thinking level %q in pattern %q. Using default instead.\n",
					invalid,
					pattern,
				)
				level = ""
			}
			return matches, level, nil
		}
		base, thinking := splitLevel(text)
		if thinking != "" {
			if level == "" {
				level = thinking
			}
			text = base
			continue
		}
		i := strings.LastIndexByte(text, ':')
		if i < 0 {
			break
		}
		if invalid == "" {
			invalid = text[i+1:]
		}
		text = text[:i]
	}
	// Also accept compact spellings used by earlier pi-go profiles.
	for _, m := range pool {
		if strings.EqualFold(strings.ReplaceAll(m.ID, "-", ""), pattern) {
			return Pool{m}, "", nil
		}
	}
	return nil, "", nil
}

func (o *Request) ResolveScope(w io.Writer, match Matcher) error {
	if o.Patterns == "" {
		return nil
	}
	candidates, err := o.Registry.Candidates(func(p string) bool {
		return p == o.Provider ||
			o.Registry.Has(p) && (o.Registry.Authenticated(p) || o.HasKey && hasProviderPattern(o.Patterns, p))
	})
	if err != nil {
		return err
	}
	if o.Provider != "" && o.Model != "" {
		candidates = append(candidates, NewRef(o.Provider, o.Model, "", 0))
	}
	seen := make(map[[2]string]bool)
	for raw := range strings.SplitSeq(o.Patterns, ",") {
		pattern := strings.TrimSpace(raw)
		if pattern == "" {
			continue
		}
		matches, level, err := candidates.scopeMatches(pattern, w, match)
		if err != nil {
			return err
		}
		if len(matches) == 0 {
			_, _ = fmt.Fprintf(w, "No models match pattern %q\n", pattern)
			continue
		}
		if len(matches) > 1 && !strings.ContainsAny(pattern, "*?[") {
			providers := map[string]bool{}
			for _, m := range matches {
				providers[m.Provider] = true
			}
			if len(providers) > 1 {
				_, _ = fmt.Fprintf(
					w,
					"Pattern %q matches several providers: %s. Use provider/id to choose one.\n",
					pattern,
					strings.Join(slices.Sorted(maps.Keys(providers)), ", "),
				)
				if o.HasKey && o.Provider == "" && !o.ExplicitModel {
					return fmt.Errorf("specify a provider for the API key")
				}
			}
		}
		for _, m := range matches {
			key := [2]string{m.Provider, m.ID}
			if !seen[key] {
				seen[key] = true
				o.Scope = append(o.Scope, catalog.Selection{Provider: m.Provider, ID: m.ID, Thinking: level})
			}
		}
	}
	return o.chooseScopedModel()
}

func hasProviderPattern(patterns, provider string) bool {
	for raw := range strings.SplitSeq(patterns, ",") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), strings.ToLower(provider)+"/") {
			return true
		}
	}
	return false
}

func (o *Request) chooseScopedModel() error {
	if len(o.Scope) == 0 {
		return fmt.Errorf("no available models match %q", o.Patterns)
	}
	if !o.ExplicitModel {
		chosen := o.Scope[0]
		for _, m := range o.Scope {
			if m.Provider == o.Provider && m.ID == o.Model {
				chosen = m
				break
			}
		}
		if chosen.Provider != o.Provider && (o.HasEndpoint || o.HasKey) &&
			(o.Provider != "" || !strings.HasPrefix(strings.ToLower(o.Patterns), strings.ToLower(chosen.Provider)+"/")) {
			return fmt.Errorf("cannot reuse explicit credentials or endpoint for %s", chosen.Provider)
		}
		o.Provider, o.Model = chosen.Provider, chosen.ID
		if !o.ExplicitThinking && chosen.Thinking != "" {
			o.Thinking = chosen.Thinking
			o.ScopedThinking = true
		}
	}
	return nil
}
