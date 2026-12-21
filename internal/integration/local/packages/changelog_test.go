package packages

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestExtensionChangelogVersions(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "pkg")
	put(t, filepath.Join(dir, "settings.json"), `{"packages":["./pkg"],"other":{"value":true}}`)
	put(t, filepath.Join(root, "extensions", "a.ts"), "")
	put(t, filepath.Join(root, "extensions", "b.ts"), "")
	put(
		t,
		filepath.Join(root, "docs", "news.md"),
		"# Release notes\r\n## [Unreleased]\r\nhidden\r\n## [1.10.0] - today\r\nnew\r\n## 1.9.9\nprevious\n## 1.9.8\nold\n",
	)
	install := func(version string) {
		t.Helper()
		put(
			t,
			filepath.Join(root, "package.json"),
			fmt.Sprintf(`{"name":"@me/test","version":%q,"pi":{"changelogPath":"docs/news.md"}}`, version),
		)
	}
	install("v1.9.8-20261020.7")
	r, err := Load(t.Context(), []string{dir}, nil, true, io.Discard)
	if err != nil || len(r.ExtensionPackages) != 1 || len(r.Extensions) != 2 {
		t.Fatal(r, err)
	}
	if u, err := ExtensionUpdates(t.Context(), dir, r.ExtensionPackages); err != nil || len(u) != 0 {
		t.Fatal(u, err)
	}
	install("1.10.0-beta.2")
	var count atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			updates, err := ExtensionUpdates(t.Context(), dir, append(r.ExtensionPackages, r.ExtensionPackages...))
			if err != nil {
				t.Error(err)
				return
			}
			for _, u := range updates {
				count.Add(1)
				if u.Name != "@me/test" || u.Version != "1.10.0-beta.2" ||
					u.Markdown != "## @me/test [1.10.0] - today\nnew\n\n## @me/test 1.9.9\nprevious" {
					t.Error(u)
				}
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
	var settings struct {
		Other                      struct{ Value bool }
		ExtensionChangelogVersions map[string]string
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || json.Unmarshal(data, &settings) != nil || !settings.Other.Value ||
		settings.ExtensionChangelogVersions[`{"source":"./pkg","scope":"user"}`] != "1.10.0-beta.2" {
		t.Fatal(string(data), err)
	}
}

func TestExtensionChangelogBoundaries(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "pkg")
	put(t, filepath.Join(base, "private.md"), "## 2.0.0\nprivate")
	put(t, filepath.Join(root, "CHANGELOG.md"), "## 2.0.0\npublic")
	p := ExtensionPackage{Root: root, Source: "./pkg", Scope: "project"}
	for _, path := range []string{"", "../private.md", filepath.Join(base, "private.md"), "missing.md", ".", "linked.md"} {
		if path == "linked.md" {
			if err := os.Symlink(filepath.Join(base, "private.md"), filepath.Join(root, path)); err != nil {
				continue
			}
		}
		put(t, filepath.Join(root, "package.json"), fmt.Sprintf(`{"version":"2.0.0","pi":{"changelogPath":%q}}`, path))
		if n, ok := p.notes(); ok {
			t.Fatal(path, n)
		}
	}
	put(t, filepath.Join(root, "package.json"), `{"version":"2.0.0"}`)
	if n, ok := p.notes(); !ok || !strings.Contains(n.text, "public") || n.name != "./pkg" {
		t.Fatal(n)
	}
	put(
		t,
		filepath.Join(base, "settings.json"),
		`{"extensionChangelogVersions":{"{\"source\":\"./pkg\",\"scope\":\"project\"}":"bad"}}`,
	)
	if u, err := ExtensionUpdates(t.Context(), base, []ExtensionPackage{p}); err != nil || len(u) != 0 {
		t.Fatal(u, err)
	}
	data, err := os.ReadFile(filepath.Join(base, "settings.json"))
	if err != nil || !strings.Contains(string(data), "2.0.0") {
		t.Fatal(string(data), err)
	}
}
