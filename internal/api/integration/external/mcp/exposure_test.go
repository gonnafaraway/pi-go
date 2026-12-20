package mcp

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestOrderedExposure(t *testing.T) {
	var cfg config
	if err := json.Unmarshal(
		[]byte(`{"toolExposure":{"get*":"hidden","*":"direct","get_tag":"deferred"}}`),
		&cfg,
	); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"get_tag": "deferred", "get_other": "hidden", "put": "direct"} {
		if got := cfg.ToolExposure.mode(name, ""); got != want {
			t.Fatal(name, got)
		}
	}
	if declarable(object{"items": object{"properties": object{"$bad": object{}}}}) {
		t.Fatal("invalid nested field")
	}
	set := Set{
		defs:     []agent.Tool{{Name: "read"}, {Name: "mcp__a__x"}, {Name: "mcp__a__y"}},
		bindings: map[string]binding{"mcp__a__y": {}},
		exposure: map[string]string{"mcp__a__x": "deferred", "mcp__a__y": "codemode"},
	}
	indirect, script, search := set.Select([]string{"mcp__a__*"}, []string{"*__y"})
	if script || !search || len(indirect) != 1 || len(set.defs) != 2 || len(set.bindings) != 0 {
		t.Fatal(set.defs)
	}
}
