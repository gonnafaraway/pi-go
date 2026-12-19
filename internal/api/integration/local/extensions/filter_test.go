package extensions

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestExtensionAllowlist(t *testing.T) {
	local, err := tools.Select([]string{"r*", "*sh"}, []string{"*sh"})
	if err != nil || len(local.Definitions()) != 1 || local.Definitions()[0].Name != "read" {
		t.Fatal(local, err)
	}
	for _, tc := range []struct {
		allow, deny string
		enabled     bool
	}{{"h*o", "", true}, {"*", "he*", false}, {"r*", "", false}, {"h.llo", "", false}} {
		set, err := NewSelected(t.Context(), local, []string{"testdata/hello.ts"}, false, tc.deny, []string{tc.allow})
		if err != nil {
			t.Fatal(err)
		}
		_, err = set.Execute(t.Context(), "hello", json.RawMessage(`{"name":"Pi"}`))
		if (err == nil) != tc.enabled {
			t.Error(tc, err)
		}
	}
}
