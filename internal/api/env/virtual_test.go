package env

import (
	"slices"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestVirtualCatalogOverlay(t *testing.T) {
	r := Registry{Custom: map[string]CustomProvider{"local": {
		BaseURL: "https://example.invalid", APIKey: "private", Models: []catalog.Model{{ID: "one"}, {ID: "two"}},
	}}}
	v := catalog.Model{Provider: "local", ID: "one", API: catalog.VirtualAPI, Name: "Route"}
	if err := r.RegisterVirtualModels([]catalog.Model{v}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterVirtualModels([]catalog.Model{v, v}); err == nil {
		t.Fatal("accepted duplicate models")
	}
	rows := slices.Collect(r.ChatModels("local"))
	if len(rows) != 2 || rows[0].API != catalog.VirtualAPI || rows[1].ID != "two" {
		t.Fatal("catalog overlay")
	}
	endpoint, err := r.Resolve("local", "one", "explicit")
	if err != nil || endpoint.API != catalog.VirtualAPI || endpoint.Key != "" || endpoint.URL != "" {
		t.Fatal("virtual endpoint inherited provider access", err)
	}
	if err := r.RegisterVirtualModels(nil); err != nil {
		t.Fatal(err)
	}
	if m, ok := r.LookupChat("local", "one"); !ok || m.API == catalog.VirtualAPI {
		t.Fatal("lost underlying model")
	}
}
