package tools

import (
	"slices"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestShellEnvironment(t *testing.T) {
	base := []string{
		"PI_SESSION_ID=parent",
		"PI_SESSION_FILE=private",
		"PI_MODEL=old",
		"OTHER=keep",
		"PI_PROVIDER=other",
		"PI_REASONING_LEVEL=high",
	}
	out := shellEnvironment(base, agent.ShellContext{ID: "child"})
	if !slices.Equal(out, []string{"OTHER=keep", "PI_SESSION_ID=child"}) || base[0] != "PI_SESSION_ID=parent" {
		t.Fatal(out, base)
	}
}
