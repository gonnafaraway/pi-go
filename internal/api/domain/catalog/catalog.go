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

type Compatibility struct {
	ImageInput           string `json:"imageInput,omitempty"`
	SendImageOptInHeader *bool  `json:"sendImageOptInHeader,omitempty"`
	Adaptive             bool   `json:"forceAdaptiveThinking,omitempty"`
}

type Tier struct {
	agent.Cost
	InputTokensAbove int `json:"inputTokensAbove"`
}

type Pricing struct {
	agent.Cost
	Tiers       []Tier   `json:"tiers,omitempty"`
	ImageOutput *float64 `json:"imageOutput,omitempty"`
}

type Resize struct {
	MaxWidth    int `json:"maxWidth"`
	MaxHeight   int `json:"maxHeight"`
	MaxBytes    int `json:"maxBytes"`
	JPEGQuality int `json:"jpegQuality"`
}

type ImageLimits struct {
	MaxPerMessage int    `json:"maxPerMessage,omitempty"`
	MaxPerRequest int    `json:"maxPerRequest,omitempty"`
	Resize        Resize `json:"resize"`
}

type InputLimits struct {
	MaxRequestBytes int         `json:"maxRequestBytes,omitempty"`
	Images          ImageLimits `json:"images"`
}

type Model struct {
	BaseURL          string             `json:"baseUrl,omitempty"`
	Output           []string           `json:"output,omitempty"`
	Headers          map[string]string  `json:"headers,omitempty"`
	InputLimits      InputLimits        `json:"inputLimits,omitzero"`
	Compat           *Compatibility     `json:"compat,omitempty"`
	ThinkingLevelMap map[string]*string `json:"thinkingLevelMap,omitempty"`
	Provider         string             `json:"provider"`
	ID               string             `json:"id"`
	API              string             `json:"api"`
	Type             string             `json:"type"`
	Name             string             `json:"name"`
	Reasoning        bool               `json:"reasoning"`
	Input            []string           `json:"input"`
	ContextWindow    int                `json:"contextWindow"`
	MaxTokens        int                `json:"maxTokens"`
	Cost             Pricing            `json:"cost"`
}

type index struct {
	models []Model
	byKind map[[3]string]Model
}

var load = sync.OnceValues(func() (index, error) {
	var providers map[string][]Model
	if err := json.Unmarshal(bundled, &providers); err != nil {
		return index{}, err
	}
	result := index{byKind: map[[3]string]Model{}}
	for _, provider := range slices.Sorted(maps.Keys(providers)) {
		for _, m := range providers[provider] {
			m.Provider = provider
			result.models = append(result.models, m)
			result.byKind[[3]string{m.Type, provider, m.ID}] = m
		}
	}
	return result, nil
})

func (m Model) clone() Model {
	m.Input = slices.Clone(m.Input)
	m.Output = slices.Clone(m.Output)
	m.Headers = maps.Clone(m.Headers)
	m.Cost.Tiers = slices.Clone(m.Cost.Tiers)
	if m.Cost.ImageOutput != nil {
		rate := *m.Cost.ImageOutput
		m.Cost.ImageOutput = &rate
	}
	if m.Compat != nil {
		c := *m.Compat
		if c.SendImageOptInHeader != nil {
			v := *c.SendImageOptInHeader
			c.SendImageOptInHeader = &v
		}
		m.Compat = &c
	}
	m.ThinkingLevelMap = maps.Clone(m.ThinkingLevelMap)
	for k, v := range m.ThinkingLevelMap {
		if v != nil {
			x := *v
			m.ThinkingLevelMap[k] = &x
		}
	}
	return m
}

func Lookup(provider, id string) (Model, bool) { return LookupKind("chat", provider, id) }
func LookupKind(kind, provider, id string) (Model, bool) {
	db, err := load()
	if err != nil {
		return Model{}, false
	}
	m, ok := db.byKind[[3]string{kind, provider, id}]
	m = m.clone()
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
		m = m.clone()
		result = append(result, m)
	}
	return result, nil
}

func (m Model) Estimate(u agent.Usage) agent.Cost {
	rates := m.Cost.Cost
	input := u.Input + u.CacheRead + u.CacheWrite
	threshold := -1
	for _, tier := range m.Cost.Tiers {
		if input > tier.InputTokensAbove && tier.InputTokensAbove > threshold {
			rates = tier.Cost
			threshold = tier.InputTokensAbove
		}
	}
	long := min(u.CacheWrite, max(0, u.CacheWrite1h))
	output := float64(u.Output) * rates.Output
	if price := m.Cost.ImageOutput; price != nil {
		images := u.Output
		if u.ImageOutput != nil {
			images = min(u.Output, max(0, *u.ImageOutput))
		}
		output = float64(u.Output-images)*rates.Output + float64(images)**price
	}
	cost := agent.Cost{
		Input:      float64(u.Input) * rates.Input / 1e6,
		Output:     output / 1e6,
		CacheRead:  float64(u.CacheRead) * rates.CacheRead / 1e6,
		CacheWrite: (float64(u.CacheWrite-long)*rates.CacheWrite + float64(long)*2*rates.Input) / 1e6,
	}
	cost.Total = cost.Input + cost.Output + cost.CacheRead + cost.CacheWrite
	return cost
}
