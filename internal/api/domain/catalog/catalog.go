// Package catalog indexes Pi's pinned, offline model metadata.
package catalog

import (
	_ "embed"
	"encoding/json"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

//go:embed models.json
var bundled []byte

type Compatibility struct {
	ThinkingConfig              string `json:"thinkingConfig,omitempty"`
	MaxTokensField              string `json:"maxTokensField,omitempty"`
	ThinkingTokenBudgetField    string `json:"thinkingTokenBudgetField,omitempty"`
	SupportsThinkingTokenBudget bool   `json:"supportsThinkingTokenBudget,omitempty"`
	StrictMode                  *bool  `json:"supportsStrictMode,omitempty"`
	StrictTools                 bool   `json:"supportsStrictTools,omitempty"`
	EagerToolInput              bool   `json:"supportsEagerToolInputStreaming,omitempty"`
	ThinkingFormat              string `json:"thinkingFormat,omitempty"`
	ReasoningEffort             *bool  `json:"supportsReasoningEffort,omitempty"`
	StreamUsage                 *bool  `json:"supportsUsageInStreaming,omitempty"`
	RequireReasoningContent     bool   `json:"requiresReasoningContentOnAssistantMessages,omitempty"`
	ImageInput                  string `json:"imageInput,omitempty"`
	SendImageOptInHeader        *bool  `json:"sendImageOptInHeader,omitempty"`
	Adaptive                    bool   `json:"forceAdaptiveThinking,omitempty"`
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

// Registration is the data portion of an extension's provider declaration.
// API keys and provider headers must not become model or session metadata.
type Registration struct {
	ID             string
	BaseURL        string
	API            string
	APIKey         string
	Headers        map[string]string
	Models         []Model
	Recommendation string
}

type Model struct {
	Rank             int                `json:"rank,omitempty"`
	BaseURL          string             `json:"baseUrl,omitempty"`
	Output           []string           `json:"output,omitempty"`
	Headers          map[string]string  `json:"headers,omitempty"`
	InputLimits      InputLimits        `json:"inputLimits,omitzero"`
	Compat           *Compatibility     `json:"compat,omitempty"`
	ThinkingLevelMap map[string]*string `json:"thinkingLevelMap,omitempty"`
	Provider         string             `json:"provider"`
	ID               string             `json:"id"`
	API              string             `json:"api"`
	Type             string             `json:"type,omitempty"`
	Name             string             `json:"name"`
	Reasoning        bool               `json:"reasoning"`
	Input            []string           `json:"input"`
	ContextWindow    int                `json:"contextWindow"`
	MaxTokens        int                `json:"maxTokens"`
	Cost             Pricing            `json:"cost"`
}

type index struct {
	chatCounts map[string]int
	models     []Model
	labels     []string
	byKind     map[[3]string]int
}

var load = sync.OnceValues(func() (index, error) {
	var providers map[string][]Model
	if err := json.Unmarshal(bundled, &providers); err != nil {
		return index{}, err
	}
	result := index{byKind: map[[3]string]int{}, chatCounts: make(map[string]int, len(providers))}
	for _, provider := range slices.Sorted(maps.Keys(providers)) {
		for _, m := range providers[provider] {
			m.Provider = provider
			if m.Type == "chat" {
				result.chatCounts[provider]++
			}
			result.byKind[[3]string{m.Type, provider, m.ID}] = len(result.models)
			result.models = append(result.models, m)
			result.labels = append(result.labels, strings.ToLower(provider+"/"+m.ID+" "+m.Name))
		}
	}
	return result, nil
})

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	return new(*value)
}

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
		c.SendImageOptInHeader = cloneBool(c.SendImageOptInHeader)
		c.ReasoningEffort = cloneBool(c.ReasoningEffort)
		c.StreamUsage = cloneBool(c.StreamUsage)
		c.StrictMode = cloneBool(c.StrictMode)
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
	i, ok := db.byKind[[3]string{kind, provider, id}]
	if !ok {
		return Model{}, false
	}
	return db.models[i].clone(), true
}

// Reference contains the immutable fields needed to resolve a model name.
type Reference struct {
	Provider, ID, Name string
	Rank               int
}

// ChatReferences avoids copying pricing, capabilities and nested provider maps.
func ChatReferences() (iter.Seq[Reference], error) {
	db, err := load()
	if err != nil {
		return nil, err
	}
	return func(yield func(Reference) bool) {
		for i := range db.models {
			m := &db.models[i]
			if m.Type == "chat" && !yield(Reference{m.Provider, m.ID, m.Name, m.Rank}) {
				return
			}
		}
	}, nil
}

// ChatCount gives callers a capacity hint before applying profile overrides.
func ChatCount(provider string) int {
	db, _ := load()
	return db.chatCounts[provider]
}

// ProviderChats clones only the matching range of the provider-sorted catalog.
func ProviderChats(provider string) iter.Seq[Model] {
	return func(yield func(Model) bool) {
		db, err := load()
		if err != nil {
			return
		}
		start, found := slices.BinarySearchFunc(db.models, provider, func(m Model, name string) int {
			return strings.Compare(m.Provider, name)
		})
		if !found {
			return
		}
		for i := start; i < len(db.models) && db.models[i].Provider == provider; i++ {
			m := &db.models[i]
			if m.Type == "chat" && !yield(m.clone()) {
				return
			}
		}
	}
}

func Search(kind, query string) ([]Model, error) {
	db, err := load()
	if err != nil {
		return nil, err
	}
	var result []Model
	words := strings.Fields(strings.ToLower(query))
	for i, label := range db.labels {
		m := &db.models[i]
		if kind != "" && kind != m.Type {
			continue
		}
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(label, w) }) {
			continue
		}
		result = append(result, m.clone())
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
