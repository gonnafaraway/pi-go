package env

import (
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type Selection struct{ Provider, ID, Thinking string }

func splitLevel(pattern string) (string, string) {
	if i := strings.LastIndexByte(pattern, ':'); i > 0 {
		switch level := pattern[i+1:]; level {
		case "off", "minimal", "low", "medium", "high", "xhigh", "max":
			return pattern[:i], level
		}
	}
	return pattern, ""
}

func (o *Options) resolveScope(w io.Writer) error {
	if o.Patterns == "" {
		return nil
	}
	var candidates []catalog.Model
	for _, p := range slices.Sorted(maps.Keys(o.Registry.Custom)) {
		for _, m := range o.Registry.Custom[p].Models {
			if m.Type == "" || m.Type == "chat" {
				m.Provider = p
				candidates = append(candidates, m)
			}
		}
	}
	rows, err := catalog.Search("chat", "")
	if err != nil {
		return err
	}
	candidates = append(candidates, rows...)
	if o.Provider != "" && o.Model != "" {
		candidates = append(candidates, catalog.Model{Provider: o.Provider, ID: o.Model})
	}
	seen := map[string]bool{}
	for _, raw := range strings.Split(o.Patterns, ",") {
		pattern, level := splitLevel(strings.TrimSpace(raw))
		pattern = strings.ToLower(pattern)
		if pattern == "" {
			continue
		}
		glob := strings.ContainsAny(pattern, "*?[")
		best := 3
		var matches []Selection
		for _, m := range candidates {
			if !o.Registry.Has(m.Provider) && m.Provider != o.Provider {
				continue
			}
			if !o.Registry.Authenticated(m.Provider) && m.Provider != o.Provider &&
				(o.Key == "" || !strings.HasPrefix(pattern, m.Provider+"/")) {
				continue
			}
			id := strings.ToLower(m.ID)
			full := strings.ToLower(m.Provider) + "/" + id
			rank := 3
			if glob {
				ok, e := path.Match(strings.ReplaceAll(pattern, "/", "\x00"), strings.ReplaceAll(full, "/", "\x00"))
				if e != nil {
					return fmt.Errorf("invalid model pattern %q: %w", pattern, e)
				}
				short, _ := path.Match(strings.ReplaceAll(pattern, "/", "\x00"), strings.ReplaceAll(id, "/", "\x00"))
				if ok || short {
					rank = 0
				}
			} else if pattern == full || pattern == id {
				rank = 0
			} else if strings.Contains(id, pattern) || strings.Contains(full, pattern) {
				rank = 1
			} else if fuzzy(pattern, full) {
				rank = 2
			}
			if rank == 3 || rank > best {
				continue
			}
			if rank < best {
				matches = nil
				best = rank
			}
			if rank > 0 && len(matches) > 0 {
				if len(m.ID) >= len(matches[0].ID) {
					continue
				}
				matches = nil
			}
			matches = append(matches, Selection{m.Provider, m.ID, level})
		}
		providers := make(map[string]bool)
		for _, m := range matches {
			providers[m.Provider] = true
		}
		if !glob && len(providers) > 1 {
			_, _ = fmt.Fprintf(
				w,
				"Model %q matches multiple providers: %s\n",
				pattern,
				strings.Join(slices.Sorted(maps.Keys(providers)), ", "),
			)
			if o.Key != "" && o.Provider == "" && !o.ExplicitModel {
				return fmt.Errorf("specify a provider for the API key")
			}
		}
		if len(matches) == 0 {
			_, _ = fmt.Fprintf(w, "No available model matches %q\n", pattern)
		}
		for _, m := range matches {
			key := m.Provider + "/" + m.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			o.Scope = append(o.Scope, m)
		}
	}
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
		if chosen.Provider != o.Provider && (o.BaseURL != "" || o.Key != "") &&
			(o.Provider != "" || !strings.HasPrefix(strings.ToLower(o.Patterns), strings.ToLower(chosen.Provider)+"/")) {
			return fmt.Errorf("cannot reuse explicit credentials or endpoint for %s", chosen.Provider)
		}
		o.Provider, o.Model = chosen.Provider, chosen.ID
		if !o.ExplicitThinking && chosen.Thinking != "" {
			o.Thinking = chosen.Thinking
			o.scopedThinking = true
		}
	}
	return nil
}

func fuzzy(query, candidate string) bool {
	for _, r := range query {
		_, tail, ok := strings.Cut(candidate, string(r))
		if !ok {
			return false
		}
		candidate = tail
	}
	return true
}
