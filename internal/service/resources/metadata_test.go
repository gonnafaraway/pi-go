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

func TestSkillExpansionReadsCurrentFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(file, []byte("---\nname: build\n---\nold"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib, err := Load("", dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("---\nname: build\n---\nCurrent body\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "<skill name=\"build\" location=\"" + file + "\">\nReferences are relative to " + dir + ".\n\nCurrent body\n</skill>\n\ncheck $1"
	if got := lib.Expand("/skill:build  check $1 "); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got := lib.Expand("/skill:build test"); got != "/skill:build test" {
		t.Fatal(got)
	}
}
