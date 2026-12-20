package modelstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

type RadiusProfile struct {
	Origin string
	Key    string
	Token  func(context.Context) (string, error)
}

// Radius is a replacement catalog, including when a gateway returns no chat
// models. Never expose a previous gateway's entries via the public snapshot.
func (s *Store) Radius(origin string) ([]catalog.Model, bool) {
	if s == nil || origin == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.entries["radius"]
	if !ok || e.Source != origin {
		return nil, false
	}
	return e.Models, true
}

func (s *Store) fetchRadius(ctx context.Context, p RadiusProfile) (entry, error) {
	origin, err := oauth.ParseRadiusOrigin(p.Origin)
	if err != nil || origin != p.Origin {
		return entry{}, errors.New("invalid Radius gateway")
	}
	key := p.Key
	if p.Token != nil {
		key, err = p.Token(ctx)
		if err != nil {
			return entry{}, err
		}
	}
	if key == "" {
		return entry{}, errors.New("missing Radius credential")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/v1/config", nil)
	if err != nil {
		return entry{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := s.client.Do(req)
	if err != nil {
		return entry{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return entry{}, fmt.Errorf("Radius config returned HTTP %d", res.StatusCode)
	}
	raw, err := readLimited(res.Body, 8<<20)
	if err != nil {
		return entry{}, err
	}
	models, err := parseRadius(raw)
	if err != nil {
		return entry{}, err
	}
	return entry{Source: origin, Models: models, CheckedAt: time.Now().UnixMilli()}, nil
}

func parseRadius(data []byte) ([]catalog.Model, error) {
	var config struct {
		BaseURL   string            `json:"baseUrl"`
		Models    []json.RawMessage `json:"models"`
		Decisions []json.RawMessage `json:"decision"`
		Images    []json.RawMessage `json:"images"`
	}
	if json.Unmarshal(data, &config) != nil || config.BaseURL == "" || config.Models == nil {
		return nil, errors.New("invalid Radius catalog")
	}
	// The gateway's baseUrl, authorization headers and API overrides are never
	// trusted as routing instructions. Only the selected issuer can receive a key.
	var models []catalog.Model
	for _, group := range []struct {
		kind, api string
		rows      []json.RawMessage
	}{
		{"chat", "pi-messages", config.Models},
		{"classifier", "pi-decision", config.Decisions},
		{"image", "pi-image", config.Images},
	} {
		for _, raw := range group.rows {
			m, ok := radiusModel(raw, group.kind, group.api)
			if ok {
				models = append(models, m)
			}
		}
	}
	models = sanitize("radius", models)
	if len(models) == 0 && len(config.Models)+len(config.Decisions)+len(config.Images) > 0 {
		return nil, errors.New("no usable models in Radius catalog")
	}
	return models, nil
}

func radiusModel(raw json.RawMessage, kind, api string) (catalog.Model, bool) {
	var row struct {
		ID        string             `json:"id"`
		Name      string             `json:"name"`
		Reasoning *bool              `json:"reasoning"`
		Thinking  map[string]*string `json:"thinkingLevelMap"`
		Input     []string           `json:"input"`
		Output    []string           `json:"output"`
		Cost      *catalog.Pricing   `json:"cost"`
		Context   int                `json:"contextWindow"`
		MaxTokens int                `json:"maxTokens"`
	}
	if json.Unmarshal(raw, &row) != nil || row.Name == "" || row.Cost == nil || row.Input == nil {
		return catalog.Model{}, false
	}
	unknown := func(v string) bool { return v != "image" && v != "text" }
	m := catalog.Model{
		Type:  kind,
		API:   api,
		ID:    row.ID,
		Name:  row.Name,
		Cost:  *row.Cost,
		Input: slices.DeleteFunc(row.Input, unknown),
	}
	if kind == "image" {
		m.Output = slices.DeleteFunc(row.Output, unknown)
		return m, slices.Contains(m.Output, "image")
	}
	if row.Context <= 0 {
		return catalog.Model{}, false
	}
	m.ContextWindow = row.Context
	if kind == "chat" {
		if row.Reasoning == nil || row.MaxTokens <= 0 {
			return catalog.Model{}, false
		}
		m.Reasoning = *row.Reasoning
		m.ThinkingLevelMap = row.Thinking
		m.MaxTokens = row.MaxTokens
	}
	return m, true
}
