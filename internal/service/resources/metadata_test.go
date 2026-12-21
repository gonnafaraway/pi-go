package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillMetadata(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"hidden", "open"} {
		base := filepath.Join(dir, name)
		if err := os.Mkdir(base, 0o700); err != nil {
			t.Fatal(err)
		}
		head := "---\nname: read-" + name + "\ndescription: >-\n  Handle <xml>\n  & more\n"
		if name == "hidden" {
			head += "disable-model-invocation: true\n"
		}
		if err := os.WriteFile(filepath.Join(base, "SKILL.md"), []byte(head+"---\nDo work"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := Load("", dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	prompt := lib.SkillPrompt()
	if len(lib.Commands()) != 2 || lib.Commands()[0].SourceInfo.Scope != "user" || strings.Contains(prompt, "hidden") ||
		!strings.Contains(prompt, "Handle &lt;xml&gt; &amp; more") ||
		!strings.Contains(lib.Expand("/skill:read-hidden"), "Do work") {
		t.Fatal(lib.Commands(), prompt)
	}
}
