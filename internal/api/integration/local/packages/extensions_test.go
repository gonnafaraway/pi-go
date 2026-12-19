package packages

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestScopedExtensions(t *testing.T) {
	dir := t.TempDir()
	project := t.TempDir()
	for _, file := range []string{"extensions/main.ts", "extensions/skip.ts", "extensions/types.d.ts", "extensions/sub/index.ts", "extensions/sub/index.js", "extensions/sub/helper.ts", "extensions/pkg/src/plugin.js", "other.ts"} {
		put(t, filepath.Join(dir, file), "export default ()=>{}")
	}
	put(t, filepath.Join(dir, "extensions/pkg/package.json"), `{"pi":{"extensions":["src/plugin.js"]}}`)
	put(t, filepath.Join(dir, "settings.json"), `{"extensions":["!extensions/skip*","./other.ts","-builtin:mcp"]}`)
	put(t, filepath.Join(project, "settings.json"), `{"extensions":["+builtin:mcp","-builtin:codemode"]}`)
	got, err := Extensions([]string{dir, project}, nil, false)
	if err != nil || len(got.Files) != 4 || got.Disabled["mcp"] || !got.Disabled["codemode"] {
		t.Fatal(got, err)
	}
	for _, file := range []string{"extensions/main.ts", "extensions/sub/index.ts", "extensions/pkg/src/plugin.js", "other.ts"} {
		if !slices.Contains(got.Files, filepath.Join(dir, file)) {
			t.Fatal(file, got)
		}
	}
	got, err = Extensions([]string{dir, project}, []string{"builtin:mcp", "./demo.ts"}, true)
	if err != nil || len(got.Files) != 0 || got.Disabled["mcp"] || !got.Disabled["codemode"] || len(got.Explicit) != 1 {
		t.Fatal(got, err)
	}
}
