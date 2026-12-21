package config

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrustAndPrecedence(t *testing.T) {
	for _, key := range []string{"PI_MODEL", "PI_PROVIDER", "PI_API", "PI_BASE_URL", "PI_SESSION_DIR"} {
		t.Setenv(key, "")
	}
	root := t.TempDir()
	t.Chdir(root)
	agentDir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	if err := os.Mkdir(".pi", 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		filepath.Join(agentDir, "settings.json"): `{"defaultProvider":"ollama","defaultModel":"global","defaultTools":["-bash","+ls"]}`,
		".pi/settings.json":                      `{"defaultModel":"project","externalEditor":"fixture-edit","shellPath":"/test/bash","shellCommandPrefix":"echo project","defaultTools":[],"defaultProjectTrust":"always"}`,
		".pi/mcp.json":                           `{"mcpServers":{}}`,
		".pi/SYSTEM.md":                          "project system",
		"AGENTS.md":                              "base",
		"AGENTS.override.md":                     "preferred",
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		argv  []string
		model string
		trust bool
	}{
		{[]string{"-p", "hello"}, "global", false},
		{[]string{"--no-approve"}, "global", false},
		{[]string{"--approve"}, "project", true},
		{[]string{"--approve", "--model", "explicit"}, "explicit", true},
		{[]string{"--mode", "rpc"}, "global", false},
		{nil, "project", true},
	} {
		o, err := ParseWithTrust(tt.argv, io.Discard, func(string) bool { return true })
		if err != nil || o.Model != tt.model || (o.MCP != "") != tt.trust ||
			(o.System == "project system") != tt.trust {
			t.Fatalf("%v: %s %s %v", tt.argv, o.Model, o.MCP, err)
		}
		if (o.ExternalEditor == "fixture-edit") != tt.trust || (o.ShellPath == "/test/bash") != tt.trust ||
			(o.ShellCommandPrefix == "echo project") != tt.trust {
			t.Fatal("shell settings bypassed trust", tt.argv)
		}
		if tt.trust && o.Tools != "" || !tt.trust && o.Tools != "read,edit,write,ls" {
			t.Fatal(o.Tools)
		}
	}
	context, err := ContextFiles(agentDir, root)
	if err != nil || !strings.Contains(context, "preferred") || strings.Contains(context, "\nbase\n") {
		t.Fatal(context, err)
	}
}
