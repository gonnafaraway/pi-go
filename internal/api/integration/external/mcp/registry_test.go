package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestRegistrationValidation(t *testing.T) {
	type fixture struct {
		Name   string          `json:"name"`
		Config json.RawMessage `json:"config"`
		Accept bool            `json:"-"`
	}
	var fixtures []fixture
	add := func(name, raw string, want bool) {
		fixtures = append(fixtures, fixture{name, json.RawMessage(raw), want})
	}
	add("my_docs-1", `{"command":"npx","args":["one"],"env":{"X":"value"},"cwd":"."}`, true)
	add("docs", `{"command":"test","type":"stdio","enabled":false}`, true)
	add("my docs", `{"command":"test"}`, false)
	add("", `{"command":"test"}`, false)
	add("docs", `{}`, false)
	add("docs", `{"command":"test","args":[5]}`, false)
	add("docs", `{"command":"test","env":{"x":1}}`, false)
	add("docs", `{"command":"test","cwd":false}`, false)
	add("docs", `{"url":"file:///tmp/server"}`, false)
	for _, fields := range []string{
		`"type":"http"`, `"type":"streamable-http"`, `"headers":{"X":"ok"}`, `"timeout":0.5`, `"protocol":"auto"`,
		`"protocol":"2026-07-28"`, `"exposure":"deferred"`, `"exposure":"codemode-deferred"`,
		`"toolExposure":{"a*":"hidden","b":"codemode-deferred"}`, `"exposure":"direct"`,
		`"oauth":{"callbackUrl":"http://localhost:9000/callback","callbackPort":9000}`,
		`"oauth":{"clientRegistration":"cimd"}`, `"oauth":{"clientRegistration":"dcr","clientName":"test"}`,
		`"oauth":{"authServerMetadataUrl":"https://auth.example.test/meta"}`,
	} {
		add("docs", `{"url":"https://example.test/mcp",`+fields+`}`, true)
	}
	for _, fields := range []string{
		`"type":"sse"`, `"type":"stdio"`, `"headers":{"X":1}`, `"timeout":0`, `"timeout":-1`, `"protocol":"other"`,
		`"exposure":"wrong"`, `"enabled":null`, `"description":12`, `"toolExposure":{"a*":"public"}`, `"toolExposure":[]`,
		`"oauth":null`, `"oauth":{"callbackUrl":"https://example.test/callback"}`, `"oauth":{"callbackPort":0}`,
		`"oauth":{"callbackUrl":"http://127.0.0.1:8123/callback","callbackPort":8124}`,
		`"oauth":{"callbackPort":65536}`, `"oauth":{"clientRegistration":"other"}`, `"oauth":{"clientName":"  "}`,
		`"oauth":{"clientRegistration":"cimd","clientId":"abc"}`, `"oauth":{"clientRegistration":"cimd","callbackUrl":"http://localhost/wrong"}`,
		`"oauth":{"authServerMetadataUrl":"http://example.test"}`,
	} {
		add("docs", `{"url":"https://example.test/mcp",`+fields+`}`, false)
	}
	accepted := make([]bool, len(fixtures))
	for i, f := range fixtures {
		err := ValidateRegistration(f.Name, f.Config)
		accepted[i] = err == nil
		if accepted[i] != f.Accept {
			t.Errorf("%q %s: accepted=%t error=%v", f.Name, f.Config, accepted[i], err)
		}
	}
	root := os.Getenv("PI_TEST_PI_NPM")
	if root == "" {
		return
	}
	raw, err := json.Marshal(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "mcp-config.mjs")
	cmd := exec.CommandContext(t.Context(), "node", runner, root)
	cmd.Stdin = bytes.NewReader(raw)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	var original []bool
	if err = json.Unmarshal(output, &original); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(original, accepted) {
		t.Fatalf("Pi: %v, Go: %v", original, accepted)
	}
	t.Logf("Pi and Go agreed on %d server configurations", len(fixtures))
}
