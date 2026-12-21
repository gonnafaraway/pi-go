package env

import (
	"fmt"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// RegisterVirtualModels installs an immutable overlay. Provider credentials and
// remote catalog updates stay separate from extension-owned selections.
func (r *Registry) RegisterVirtualModels(models []catalog.Model) error {
	if len(models) == 0 {
		r.virtuals = nil
		return nil
	}
	next := make(map[string][]catalog.Model)
	for _, m := range models {
		if m.API != catalog.VirtualAPI || m.Provider == "" || m.ID == "" ||
			strings.TrimSpace(m.Provider) != m.Provider || strings.TrimSpace(m.ID) != m.ID ||
			strings.ContainsAny(m.Provider, "/\t\r\n\x00") || strings.ContainsAny(m.ID, "\t\r\n\x00") {
			return fmt.Errorf("invalid virtual model %q/%q", m.Provider, m.ID)
		}
		for _, other := range next[m.Provider] {
			if m.ID == other.ID {
				return fmt.Errorf("duplicate virtual model %s/%s", m.Provider, m.ID)
			}
		}
		next[m.Provider] = append(next[m.Provider], m)
	}
	r.virtuals = next
	return nil
}

func (r Registry) virtual(provider, id string) (catalog.Model, bool) {
	for _, m := range r.virtuals[provider] {
		if m.ID == id {
			return m, true
		}
	}
	return catalog.Model{}, false
}

func (r Registry) IsVirtual(provider, id string) bool {
	_, ok := r.virtual(provider, id)
	return ok
}

func (r Registry) virtualOnly(provider string) bool {
	_, builtin := providerPresets[provider]
	_, custom := r.Custom[provider]
	return !builtin && !custom && len(r.virtuals[provider]) != 0
}
