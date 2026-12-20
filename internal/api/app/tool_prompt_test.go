package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestToolPromptContributions(t *testing.T) {
	base, err := tools.New("powershell,bash", "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "example.ts")
	code := `export default pi => {
    pi.registerTool({name: "check", description:"Full description", parameters: {type:"object"},
      promptSnippet: "  Run \n checks ", promptGuidelines:["  Check results ", "Check results", " ", "Be concise in your responses"],
      execute() { return { content: [] }; }
    });
  };`
	if err := os.WriteFile(path, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := extensions.New(t.Context(), base, []string{path}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	defs := set.Definitions()
	p := buildPrompt(env.Options{}, defs, "/project", "", "", "")
	if !strings.Contains(p.Tools, "- check: Run checks\n") || strings.Contains(p.Tools, "Full description") ||
		!strings.Contains(p.Rules, "Use bash or PowerShell") || strings.Count(p.Rules, "PI_*") != 1 ||
		strings.Count(p.Rules, "- Check results") != 1 || strings.Count(p.Rules, "Be concise") != 1 {
		t.Fatal(p)
	}
	raw, err := json.Marshal(defs)
	if err != nil || strings.Contains(string(raw), "Check results") ||
		!strings.Contains(string(raw), "Full description") {
		t.Fatal(err, string(raw))
	}
}
