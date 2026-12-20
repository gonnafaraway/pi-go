package modelstore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const (
	routerBase = "https://openrouter.ai/api/v1"
	routerUS   = "https://us.openrouter.ai/api/v1"
)

// RouterProfile binds personalized catalog data to both the key and its
// service region. Never derive the destination from an arbitrary proxy URL.
type RouterProfile struct {
	base string
	key  string
}

func RouterEndpoint(base string) (string, bool) {
	if base == "" {
		return routerBase, true
	}
	switch strings.TrimRight(base, "/") {
	case routerBase:
		return routerBase, true
	case routerUS:
		return routerUS, true
	default:
		return "", false
	}
}

func NewRouterProfile(base, key string) RouterProfile {
	endpoint, ok := RouterEndpoint(base)
	if !ok || key == "" {
		return RouterProfile{}
	}
	return RouterProfile{base: endpoint, key: key}
}

type routerAccount struct {
	Fingerprint string           `json:"fingerprint"`
	Models      OpenRouterModels `json:"models"`
}

// OpenRouterModels is an immutable view of one key's chat catalog. A nil
// view means no restrictions are known. An empty view disallows all chats.
type OpenRouterModels map[string]limits

type limits struct {
	Context int              `json:"context,omitempty"`
	Output  int              `json:"output,omitempty"`
	Pricing *catalog.Pricing `json:"pricing,omitempty"`
}

func (models OpenRouterModels) Allows(provider, id string) bool {
	if models == nil || provider != "openrouter" {
		return true
	}
	_, ok := models[id]
	return ok
}

func (models OpenRouterModels) Apply(m catalog.Model) (catalog.Model, bool) {
	if models == nil || m.Provider != "openrouter" || m.Type != "chat" {
		return m, true
	}
	rule, ok := models[m.ID]
	if !ok {
		return catalog.Model{}, false
	}
	if rule.Context > 0 {
		m.ContextWindow = rule.Context
	}
	if rule.Output > 0 {
		m.MaxTokens = rule.Output
	}
	if rule.Pricing != nil {
		m.Cost = *rule.Pricing
		m.Cost.Tiers = slices.Clone(m.Cost.Tiers)
	}
	return m, true
}

func (profile RouterProfile) fingerprint() string {
	key := profile.key
	if profile.base != routerBase {
		key = profile.base + "\x00" + key
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("pi-go/openrouter/models/user\x00"+key)))
}

func (s *Store) OpenRouter(profile RouterProfile) OpenRouterModels {
	if s == nil || profile.key == "" {
		return nil
	}
	s.mu.RLock()
	account := s.entries["openrouter"].Account
	s.mu.RUnlock()
	if account == nil || account.Fingerprint != profile.fingerprint() {
		return nil
	}
	return account.Models
}

func (s *Store) fetchAccount(ctx context.Context, profile RouterProfile) (*routerAccount, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profile.base+"/models/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+profile.key)
	client := *s.client
	client.Timeout = 15 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, nil
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("OpenRouter user models returned HTTP %d", resp.StatusCode)
	}
	raw, err := readLimited(resp.Body, maxStore)
	if err != nil {
		return nil, err
	}
	models, err := decodeUserModels(raw)
	if err != nil {
		return nil, err
	}
	return &routerAccount{Fingerprint: profile.fingerprint(), Models: models}, nil
}

type userModel struct {
	ID      string `json:"id"`
	Context int    `json:"context_length"`
	Top     struct {
		Context int `json:"context_length"`
		Output  int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Pricing *routerPricing `json:"pricing"`
}

func decodeUserModels(raw []byte) (OpenRouterModels, error) {
	var response struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Data == nil {
		return nil, errors.New("invalid OpenRouter user model list")
	}
	models := make(OpenRouterModels, len(response.Data))
	for _, row := range response.Data {
		var m userModel
		if json.Unmarshal(row, &m) != nil || m.ID == "" {
			continue
		}
		rule := limits{Context: m.Top.Context, Output: m.Top.Output}
		if rule.Context <= 0 {
			rule.Context = m.Context
		}
		if m.Pricing != nil {
			rule.Pricing = m.Pricing.convert()
		}
		models[m.ID] = rule
	}
	return models, nil
}

type rates struct {
	Prompt     string `json:"prompt"`
	Completion string `json:"completion"`
	Read       string `json:"input_cache_read"`
	Write      string `json:"input_cache_write"`
}

type routerPricing struct {
	rates
	Overrides []struct {
		rates
		MinTokens *int            `json:"min_prompt_tokens"`
		Start     json.RawMessage `json:"utc_start"`
		End       json.RawMessage `json:"utc_end"`
		Days      json.RawMessage `json:"utc_days"`
	} `json:"overrides"`
}

func perMillion(raw string, fallback float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v*1e12, 0) {
		return fallback
	}
	return math.Round(v*1e12) / 1e6
}

func (r rates) cost(base agent.Cost) agent.Cost {
	return agent.Cost{
		Input: perMillion(r.Prompt, base.Input), Output: perMillion(r.Completion, base.Output),
		CacheRead: perMillion(r.Read, base.CacheRead), CacheWrite: perMillion(r.Write, base.CacheWrite),
	}
}

func (p routerPricing) convert() *catalog.Pricing {
	result := &catalog.Pricing{Cost: p.cost(agent.Cost{})}
	for _, tier := range p.Overrides {
		if tier.MinTokens == nil || tier.Start != nil || tier.End != nil || tier.Days != nil {
			continue
		}
		result.Tiers = append(
			result.Tiers,
			catalog.Tier{Cost: tier.cost(result.Cost), InputTokensAbove: *tier.MinTokens},
		)
	}
	return result
}
