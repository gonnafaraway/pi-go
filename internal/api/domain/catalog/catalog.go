// Package catalog indexes Pi's pinned, offline model metadata.
package catalog

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

//go:embed models.json
var bundled []byte

type Model struct {
	Provider      string     `json:"provider"`
	ID            string     `json:"id"`
	API           string     `json:"api"`
	Type          string     `json:"type"`
	Name          string     `json:"name"`
	Reasoning     bool       `json:"reasoning"`
	Input         []string   `json:"input"`
	ContextWindow int        `json:"contextWindow"`
	MaxTokens     int        `json:"maxTokens"`
	Cost          agent.Cost `json:"cost"`
}

type index struct {
	models []Model
	chat   map[string]Model
}

var load = sync.OnceValues(func() (index, error) {
	var providers map[string][]Model
	if err := json.Unmarshal(bundled, &providers); err != nil {
		return index{}, err
	}
	result := index{chat: map[string]Model{}}
	for _, provider := range slices.Sorted(maps.Keys(providers)) {
		for _, m := range providers[provider] {
			m.Provider = provider
			result.models = append(result.models, m)
			if m.Type == "chat" {
				result.chat[provider+"/"+m.ID] = m
			}
		}
	}
	return result, nil
})

func Lookup(provider, id string) (Model, bool) {
	db, err := load()
	if err != nil {
		return Model{}, false
	}
	m, ok := db.chat[provider+"/"+id]
	m.Input = slices.Clone(m.Input)
	return m, ok
}

func Search(kind, query string) ([]Model, error) {
	db, err := load()
	if err != nil {
		return nil, err
	}
	var result []Model
	words := strings.Fields(strings.ToLower(query))
	for _, m := range db.models {
		if kind != "" && kind != m.Type {
			continue
		}
		label := strings.ToLower(m.Provider + "/" + m.ID + " " + m.Name)
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(label, w) }) {
			continue
		}
		m.Input = slices.Clone(m.Input)
		result = append(result, m)
	}
	return result, nil
}

func (m Model) Estimate(u agent.Usage) agent.Cost {
	cost := agent.Cost{
		Input:      float64(u.Input) * m.Cost.Input / 1e6,
		Output:     float64(u.Output) * m.Cost.Output / 1e6,
		CacheRead:  float64(u.CacheRead) * m.Cost.CacheRead / 1e6,
		CacheWrite: float64(u.CacheWrite) * m.Cost.CacheWrite / 1e6,
	}
	cost.Total = cost.Input + cost.Output + cost.CacheRead + cost.CacheWrite
	return cost
}
