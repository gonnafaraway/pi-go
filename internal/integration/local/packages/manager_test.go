package packages

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLifecycle(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(dir, "personal"))
	put(t, "personal/settings.json", `{"custom":{"preserve":true}}`)
	put(
		t,
		"sample/package.json",
		`{"pi":{"prompts":["assets/*.md","!assets/skip.md"],"skills":["skills"],"extensions":["src/start.ts"],"themes":["themes"]}}`,
	)
	for _, file := range []string{"assets/show.md", "assets/skip.md", "skills/one/SKILL.md", "src/start.ts", "src/no.ts", "themes/sample.json"} {
		put(t, filepath.Join("sample", file), "test")
	}
	var out bytes.Buffer
	for _, args := range [][]string{{"install", "./sample"}, {"install", "./sample"}, {"list"}, {"update", "--extensions", "--offline"}} {
		if handled, err := Command(t.Context(), args, &out); err != nil || !handled {
			t.Fatal(err)
		}
	}
	r, err := Load(t.Context(), []string{"personal"}, nil, true, io.Discard)
	if err != nil || len(r.Extensions) != 1 || len(r.Skills) != 1 || len(r.Prompts) != 1 || len(r.Themes) != 1 {
		t.Fatal(r, err)
	}
	if !strings.Contains(out.String(), "sample") {
		t.Fatal(out.String())
	}
	if _, err = Command(t.Context(), []string{"remove", "./sample"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg, err := read("personal")
	if err != nil || len(cfg.entries) != 0 || cfg.raw["custom"] == nil {
		t.Fatal(cfg, err)
	}
	if _, err = os.Stat("sample/src/start.ts"); err != nil {
		t.Fatal(err)
	}
}

func TestObjectFiltersAndOffline(t *testing.T) {
	dir := t.TempDir()
	put(
		t,
		filepath.Join(dir, "settings.json"),
		`{"packages":[{"source":"./p","prompts":["prompts/*.md","!prompts/no.md"],"extensions":[]},"npm:@example/unavailable@1.2.3"]}`,
	)
	for _, file := range []string{"p/prompts/yes.md", "p/prompts/no.md", "p/extensions/code.ts"} {
		put(t, filepath.Join(dir, file), "test")
	}
	var warnings bytes.Buffer
	r, err := Load(t.Context(), []string{dir}, nil, true, &warnings)
	if err != nil || len(r.Extensions) != 0 || len(r.Prompts) != 1 || !strings.Contains(warnings.String(), "offline") {
		t.Fatal(r, warnings.String(), err)
	}
	for _, tc := range []struct{ raw, key string }{{"git:github.com/a/b@v1", "https://github.com/a/b"}, {"npm:@a/b@1.2.3", "npm:@a/b"}} {
		s, err := parse(dir, tc.raw)
		if err != nil || s.key != tc.key {
			t.Fatal(s, err)
		}
	}
}
