package env

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// Provider defaults are applied before each explicit definition. Overrides
// apply last, including to models registered by an extension after startup.
func (p *CustomProvider) UnmarshalJSON(raw []byte) error {
	type plain CustomProvider
	var cfg struct {
		plain
		Overrides map[string]json.RawMessage `json:"modelOverrides"`
		Compat    json.RawMessage            `json:"compat"`
		Models    []json.RawMessage          `json:"models"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	provider := CustomProvider(cfg.plain)
	provider.modelHeaders = make(map[string]map[string]string)
	provider.ModelOverrides = make(map[string]catalog.ChatOverride, len(cfg.Overrides))
	if len(cfg.Compat) > 0 {
		data, err := json.Marshal(map[string]json.RawMessage{"compat": cfg.Compat})
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &provider.defaults); err != nil {
			return err
		}
	}
	for i, data := range cfg.Models {
		m := provider.defaults.Apply(catalog.Model{})
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("model %d: %w", i, err)
		}
		if m.Type == "" || m.Type == "chat" {
			provider.modelHeaders[m.ID] = m.Headers
			m.Headers = nil
		}
		provider.Models = append(provider.Models, m)
	}
	for id, raw := range cfg.Overrides {
		var override catalog.ChatOverride
		if err := json.Unmarshal(raw, &override); err != nil {
			return fmt.Errorf("model override %q: %w", id, err)
		}
		provider.ModelOverrides[id] = override
		var request struct{ Headers map[string]string }
		if err := json.Unmarshal(raw, &request); err != nil {
			return fmt.Errorf("model override headers %q: %w", id, err)
		}
		if len(request.Headers) > 0 {
			if provider.modelHeaders[id] == nil {
				provider.modelHeaders[id] = request.Headers
			} else {
				maps.Copy(provider.modelHeaders[id], request.Headers)
			}
		}
	}
	*p = provider
	return nil
}

func (p CustomProvider) model(m catalog.Model) catalog.Model {
	return p.ModelOverrides[m.ID].Apply(p.defaults.Apply(m))
}

func (r Registry) applyModelNames(pool modelPool) {
	var renamed bool
	for _, p := range r.Custom {
		if len(p.ModelOverrides) > 0 {
			renamed = true
			break
		}
	}
	if !renamed {
		return
	}
	for i, ref := range pool {
		name := r.Custom[ref.provider].ModelOverrides[ref.id].Name
		if name != "" {
			pool[i] = reference(ref.provider, ref.id, name, ref.rank)
		}
	}
}
