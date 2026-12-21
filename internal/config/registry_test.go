package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCustomEndpoint(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, key := range []string{"PI_MODEL", "PI_PROVIDER", "PI_API", "PI_API_KEY", "PI_BASE_URL"} {
		t.Setenv(key, "")
	}
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("TEST_PI_KEY", "stored")
	t.Setenv("TEST_PI_HEADER", "example")
	for file, data := range map[string]string{
		"models.json": `{"providers":{"custom":{"baseUrl":"https://example.org/v1","api":"openai-responses","apiKey":"fallback","headers":{"X-Example":"${TEST_PI_HEADER}"},"models":[{"id":"demo"}]}}}`,
		"auth.json":   `{"custom":{"type":"api_key","key":"$TEST_PI_KEY"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		argv    []string
		key     string
		headers int
	}{
		{[]string{"--provider", "custom"}, "stored", 1},
		{[]string{"--model", "custom/demo", "--api-key", "explicit"}, "explicit", 1},
		{[]string{"--provider", "custom", "--model", "demo", "--base-url", "https://other.invalid"}, "", 0},
	} {
		o, err := Parse(tt.argv, io.Discard)
		if err != nil || o.Key != tt.key || len(o.Headers) != tt.headers || o.Model != "demo" {
			t.Fatalf("incorrect resolution for %s: %v", tt.argv[0], err)
		}
	}
	if _, err := expandValue("!untrusted-command"); err == nil {
		t.Fatal("command expansion allowed")
	}
}
