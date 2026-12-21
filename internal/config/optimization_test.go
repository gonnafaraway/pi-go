package config

import (
	"io"
	"strings"
	"testing"
)

func TestComplexModelRouting(t *testing.T) {
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	args := []string{"--offline", "--print", "--provider", "openai", "--complex-model", "gpt-4.1"}
	for _, data := range []struct {
		prompt string
		extra  []string
		want   string
	}{
		{strings.Repeat("x", 4096), nil, "gpt-4.1"},
		{strings.Repeat("x", 4096), []string{"--model", "gpt-4.1-mini"}, "gpt-4.1-mini"},
	} {
		o, err := Parse(append(append(args, data.extra...), data.prompt), io.Discard)
		if err != nil || o.Model != data.want {
			t.Fatal(o.Model, err)
		}
	}
	for _, bad := range [][]string{{"--metrics", "x"}, {"--task-id", "id"}, {"--verify-command", "true"}, {"--resume-stream"}, {"--print", "--complex-model", "x/y"}} {
		if _, err := Parse(bad, io.Discard); err == nil {
			t.Fatal(bad)
		}
	}
}
