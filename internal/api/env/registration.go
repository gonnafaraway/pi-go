package env

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

// RegisterProviders composes the declarative registrations for one startup.
// Validate the entire batch before making any change visible to selectors.
func (r *Registry) RegisterProviders(entries []catalog.Registration) error {
	if len(entries) == 0 {
		return nil
	}
	next := *r
	next.Custom = maps.Clone(r.Custom)
	if next.Custom == nil {
		next.Custom = map[string]CustomProvider{}
	}
	next.recommendations = maps.Clone(r.recommendations)
	if next.recommendations == nil {
		next.recommendations = map[string]string{}
	}
	for _, entry := range entries {
		if err := next.registerProvider(entry); err != nil {
			return fmt.Errorf("provider %q: %w", entry.ID, err)
		}
	}
	next.registrations = slices.Concat(r.registrations, entries)
	*r = next
	return nil
}

// Reload reapplies in-memory registrations after an account change.
func (r Registry) Reload(dir string) (Registry, error) {
	next, err := LoadRegistry(dir)
	if err != nil {
		return Registry{}, err
	}
	if err := next.RegisterProviders(r.registrations); err != nil {
		return Registry{}, err
	}
	next.virtuals = r.virtuals
	return next, nil
}

func (r *Registry) registerProvider(entry catalog.Registration) error {
	id := entry.ID
	if id == "" || strings.TrimSpace(id) != id || strings.ContainsAny(id, "\t\r\n\x00") {
		return errors.New("invalid id")
	}
	current := r.Custom[id]
	preset, builtin := providerPresets[id]
	base := current.BaseURL
	if base == "" {
		base = preset.URL
	}
	if entry.BaseURL != "" {
		endpoint, err := url.Parse(entry.BaseURL)
		if err != nil || endpoint.User != nil || endpoint.Host == "" ||
			(endpoint.Scheme != "https" && endpoint.Scheme != "http") {
			return errors.New("invalid endpoint")
		}
		// An extension may add models to an existing account. Changing
		// where its credentials go requires an explicit models.json entry.
		if base != "" && strings.TrimRight(entry.BaseURL, "/") != strings.TrimRight(base, "/") {
			return errors.New("configure the endpoint override in models.json")
		}
		if base == "" {
			if _, ok := r.keys[id]; ok {
				return errors.New("configure the account endpoint in models.json")
			}
			current.BaseURL = entry.BaseURL
		}
	}
	if !builtin && current.BaseURL == "" {
		return errors.New("missing baseUrl")
	}
	if entry.API != "" {
		current.API = entry.API
	}
	if entry.APIKey != "" {
		current.APIKey = entry.APIKey
	}
	if len(entry.Headers) > 0 {
		headers := maps.Clone(entry.Headers)
		for name, value := range current.Headers {
			if _, ok := headers[name]; !ok {
				headers[name] = value
			}
		}
		current.Headers = headers
	}
	if len(entry.Models) > 0 {
		seen := map[string]bool{}
		models := make([]catalog.Model, 0, len(entry.Models)+len(current.Models))
		for _, m := range entry.Models {
			if m.ID == "" || seen[m.ID] || (m.Type != "" && m.Type != "chat") {
				return errors.New("expected unique chat model ids")
			}
			if !builtin && m.API == "" && current.API == "" {
				return fmt.Errorf("model %q needs an API", m.ID)
			}
			if m.BaseURL != "" || len(m.Headers) != 0 {
				return errors.New("set the endpoint and headers on the provider")
			}
			m.Type, m.Provider = "chat", id
			if m.Name == "" {
				m.Name = m.ID
			}
			if m.API == "" {
				m.API = current.API
			}
			if m.API == "" {
				m.API = DefaultAPI(id)
			}
			models = append(models, m)
			seen[m.ID] = true
		}
		for _, m := range current.Models {
			if !seen[m.ID] {
				models = append(models, m)
			}
		}
		current.Models = models
	}
	if !builtin && len(current.Models) == 0 {
		return errors.New("missing chat models")
	}
	r.Custom[id] = current
	if entry.Recommendation != "" {
		r.recommendations[id] = entry.Recommendation
	}
	return nil
}

// A provider hint never makes an unknown or account-filtered model eligible.
func (r Registry) recommended(provider string) string {
	id := r.recommendations[provider]
	if id == "" && provider == "radius" && r.BuiltinEndpoint(provider) {
		if origin, err := oauth.RadiusOrigin(); err == nil {
			id = r.Remote.RadiusDefault(origin)
		}
	}
	if id == "" {
		return ""
	}
	if _, ok := r.LookupChat(provider, id); ok {
		return id
	}
	return ""
}
