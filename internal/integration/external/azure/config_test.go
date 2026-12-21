package azure

import "testing"

func TestEndpoint(t *testing.T) {
	t.Setenv("AZURE_OPENAI_RESOURCE_NAME", "test-1")
	t.Setenv("AZURE_OPENAI_BASE_URL", "")
	for input, want := range map[string]string{
		"": "https://test-1.openai.azure.com/openai/v1",
		"https://test.openai.azure.com/openai?api-version=old": "https://test.openai.azure.com/openai/v1",
		"https://test.ai.azure.com/openai/v1/responses/":       "https://test.ai.azure.com/openai/v1",
		"https://test.cognitiveservices.azure.com/":            "https://test.cognitiveservices.azure.com/openai/v1",
		"https://private.test/proxy/v1/":                       "https://private.test/proxy/v1",
		"https://example.openai.azure.com.example.org/openai":  "https://example.openai.azure.com.example.org/openai",
	} {
		got, err := BaseURL(input)
		if err != nil || got != want {
			t.Errorf("BaseURL(%q) = %q, %v, want %q", input, got, err, want)
		}
	}
	t.Setenv("AZURE_OPENAI_BASE_URL", "https://proxy.test/v1/")
	if got, err := BaseURL(""); err != nil || got != "https://proxy.test/v1" {
		t.Fatal(got, err)
	}
	t.Setenv("AZURE_OPENAI_BASE_URL", "")
	t.Setenv("AZURE_OPENAI_RESOURCE_NAME", "bad.example/path")
	for _, bad := range []string{"", "file:///tmp", "https://user@host", "https://host/path?foo=bar", "invalid"} {
		if _, err := BaseURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestDeploymentAndVersion(t *testing.T) {
	t.Setenv("AZURE_OPENAI_DEPLOYMENT_NAME_MAP", "bad,gpt=a, gpt = b, gpt= ,other=c")
	t.Setenv("AZURE_OPENAI_API_VERSION", "2025-01-01-preview")
	var opts Options
	if opts.Deployment("gpt") != "b" || opts.Deployment("unknown") != "unknown" ||
		opts.ResponsesPath() != "/responses?api-version=2025-01-01-preview" {
		t.Fatal("environment ignored")
	}
	opts = Options{DeploymentName: "override", APIVersion: "v1&next=1"}
	if opts.Deployment("gpt") != "override" || opts.ResponsesPath() != "/responses?api-version=v1%26next%3D1" {
		t.Fatal("incorrect overrides")
	}
}
