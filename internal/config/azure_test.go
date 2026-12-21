package config

import (
	"io"
	"testing"
)

func TestAzureSelection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, key := range []string{"PI_API", "PI_API_KEY", "PI_MODEL", "PI_BASE_URL", "AZURE_OPENAI_RESOURCE_NAME", "AZURE_OPENAI_BASE_URL"} {
		t.Setenv(key, "")
	}
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("AZURE_OPENAI_API_KEY", "resource-key")
	var registry Registry
	if registry.Authenticated("azure") {
		t.Fatal("missing resource")
	}
	if _, err := registry.Resolve("azure", "", ""); err == nil {
		t.Fatal("accepted missing resource")
	}
	t.Setenv("AZURE_OPENAI_RESOURCE_NAME", "demo")
	if !registry.Authenticated("azure") {
		t.Fatal("configured resource is unavailable")
	}
	for _, tc := range []struct {
		args                  []string
		base, model, api, key string
	}{
		{nil, "https://demo.openai.azure.com/openai/v1", "gpt-6.2-sol", "azure-openai-responses", "resource-key"},
		{[]string{"--model", "deepseek-v4-pro"}, "https://demo.openai.azure.com/openai/v1", "deepseek-v4-pro", "openai-completions", "resource-key"},
		{[]string{"--base-url", "https://proxy.invalid", "--model", "deepseek-v4-pro"}, "https://proxy.invalid", "deepseek-v4-pro", "openai-completions", ""},
	} {
		o, err := Parse(append([]string{"--provider", "azure", "--no-approve"}, tc.args...), io.Discard)
		if err != nil || o.BaseURL != tc.base || o.Model != tc.model || o.API != tc.api || o.Key != tc.key {
			t.Errorf("%v: %s %s %s %v", tc.args, o.BaseURL, o.Model, o.API, err)
		}
	}
}
