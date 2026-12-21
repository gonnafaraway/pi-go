package model

import (
	"fmt"
	"regexp"
	"strings"
)

type Ref struct {
	Provider, ID      string
	short, full, name string
	Rank              int
}

func NewRef(provider, id, name string, rank int) *Ref {
	return &Ref{
		Provider: provider, ID: id, Rank: rank, short: strings.ToLower(id),
		full: strings.ToLower(provider + "/" + id), name: strings.ToLower(name),
	}
}

type Pool []*Ref

// Provider IDs can themselves contain slashes, e.g. a local server's URL.
func (pool Pool) split(text string) (string, string) {
	for i := strings.LastIndexByte(text, '/'); i > 0; i = strings.LastIndexByte(text[:i], '/') {
		prefix := strings.TrimSpace(text[:i])
		for _, m := range pool {
			if strings.EqualFold(m.Provider, prefix) {
				return m.Provider, strings.TrimSpace(text[i+1:])
			}
		}
	}
	return "", ""
}

var datedModel = regexp.MustCompile(`-[0-9]{8}$`)

func preferred(a, b *Ref) bool {
	if a.Rank != b.Rank {
		return a.Rank < b.Rank
	}
	ad, bd := datedModel.MatchString(a.ID), datedModel.MatchString(b.ID)
	if ad != bd {
		return !ad
	}
	return a.short > b.short
}

func (pool Pool) partial(text, provider string) Pool {
	var matches Pool
	for _, m := range pool {
		if provider != "" && m.Provider != provider {
			continue
		}
		if strings.Contains(m.short, text) || strings.Contains(m.name, text) {
			matches = append(matches, m)
		}
	}
	return matches
}

func (pool Pool) best() Pool {
	var result Pool
	for _, m := range pool {
		if len(result) == 0 || preferred(m, result[0]) {
			result = append(result[:0], m)
		} else if m.ID == result[0].ID {
			result = append(result, m)
		}
	}
	return result
}

func (pool Pool) configured(usable func(string) bool) Pool {
	if len(pool) < 2 {
		return pool
	}
	var matches Pool
	for _, m := range pool {
		if usable(m.Provider) {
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
func (pool Pool) lookup(text string, partial bool, usable func(string) bool) Pool {
	if text == "" {
		return nil
	}
	text = strings.ToLower(text)
	provider, id := pool.split(text)
	var named, raw Pool
	for _, m := range pool {
		if m.short == text {
			raw = append(raw, m)
		}
		if m.Provider == provider && m.short == id && len(named) == 0 {
			named = Pool{m}
		}
	}
	if provider != "" && len(named) == 0 {
		for _, m := range raw {
			if m.Provider == provider {
				named = Pool{m}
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
		var alternatives Pool
		for _, m := range raw {
			if m.Provider != provider && usable(m.Provider) {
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

func (pool Pool) glob(pattern string, match Matcher) (Pool, error) {
	pattern = strings.ToLower(pattern)
	var matches Pool
	for _, m := range pool {
		full, err := match(pattern, m.full)
		if err != nil {
			return nil, fmt.Errorf("invalid model pattern %q: %w", pattern, err)
		}
		short, _ := match(pattern, m.short)
		if full || short {
			matches = append(matches, m)
		}
	}
	return matches, nil
}
