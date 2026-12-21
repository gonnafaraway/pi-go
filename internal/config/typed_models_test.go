package config

import (
	"strings"
	"testing"
)

func TestTypedEndpointAccess(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "typed-secret")
	t.Setenv("OPENCODE_API_KEY", "opencode-secret")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "test_account")
	r := Registry{}
	for _, test := range []struct{ provider, id, base, key string }{
		{"typesafe", "jev-latest", "https://api.typesafe.ai/v1", "typed-secret"},
		{"opencode", "jev-1.13", "https://opencode.ai/inference/systemone/v1", "opencode-secret"},
	} {
		m, err := r.ResolveTyped("classifier", test.provider, test.id)
		if err != nil || m.Key != test.key || strings.TrimRight(m.URL, "/") != test.base ||
			m.API != "typesafe-system-one" {
			t.Errorf("unexpected access for %s: %v", test.provider, err)
		}
	}
	cloud, err := r.ResolveTyped("classifier", "cloudflare-workers-ai", "typesafe/jev")
	if err != nil || !strings.HasSuffix(cloud.URL, "/accounts/test_account/ai") {
		t.Fatal(cloud.URL, err)
	}
	r.Custom = map[string]CustomProvider{"typesafe": {BaseURL: "https://replacement.invalid"}}
	endpoint, err := r.ResolveTyped("classifier", "typesafe", "jev-latest")
	if err != nil || endpoint.Key != "" || endpoint.URL != "https://replacement.invalid" {
		t.Fatal("forwarded environment key to custom host", err)
	}
	if _, err := r.ResolveTyped("image", "typesafe", "jev-latest"); err == nil {
		t.Fatal("accepted wrong model type")
	}
}
