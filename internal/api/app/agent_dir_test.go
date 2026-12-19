package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGlobalAgentDir(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	dir := filepath.Join(base, "profile folder")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_CODING_AGENT_DIR", base)
	t.Setenv("OPENROUTER_API_KEY", "")
	if err := os.WriteFile(
		filepath.Join(dir, "auth.json"),
		[]byte(`{"openrouter":{"type":"api_key","key":"test-only"}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--agent-dir", "profile folder", "auth", "check", "openrouter"}, {"auth", "--agent-dir=" + dir, "check", "openrouter"}, {"auth", "check", "openrouter", "--agent-dir", dir}} {
		var out bytes.Buffer
		if err := Run(
			t.Context(),
			args,
			nil,
			&out,
			io.Discard,
		); err != nil ||
			strings.TrimSpace(out.String()) != "ready" {
			t.Fatal(args, out.String(), err)
		}
	}
	if os.Getenv("PI_CODING_AGENT_DIR") != base {
		t.Fatal("global state changed")
	}
	args, err := agentDirArgs(
		[]string{"--agent-dir", dir, "mcp", "add", "test", "--", "server", "--agent-dir", "ignored"},
	)
	if err != nil ||
		!slices.Equal(
			args,
			[]string{"mcp", "add", "--agent-dir", dir, "test", "--", "server", "--agent-dir", "ignored"},
		) {
		t.Fatal(args, err)
	}
	if _, err = agentDirArgs([]string{"list", "--agent-dir"}); err == nil {
		t.Fatal("missing directory accepted")
	}
}
