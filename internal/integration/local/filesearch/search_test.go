package filesearch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func searchTree(t *testing.T, options SearchOptions, paths ...string) *FileSearch {
	t.Helper()
	root := t.TempDir()
	for _, name := range paths {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	skip := false
	options.GitIgnore = &skip
	s, err := OpenSearch(t.Context(), root, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	settled(t, s, "", 20)
	return s
}

func settled(t *testing.T, s *FileSearch, query string, limit int) SearchResults {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		result, err := s.Query(t.Context(), query, limit)
		if err != nil {
			t.Fatal(err)
		}
		if result.Complete {
			return result
		}
		if time.Now().After(deadline) {
			t.Fatal("walk did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}

func checkPaths(t *testing.T, s *FileSearch, query string, want ...string) {
	t.Helper()
	result := settled(t, s, query, max(1, len(want)))
	var got []string
	for _, m := range result.Matches {
		name := m.Path
		if m.Dir {
			name += "/"
		}
		got = append(got, name)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%q: got %q want %q", query, got, want)
	}
}

func TestSearchScope(t *testing.T) {
	s := searchTree(
		t,
		SearchOptions{},
		"Development/pi/packages/tui/src/index.ts",
		"Development/pi/README.md",
		"Development/other/packages/x.ts",
		"packages/root.ts",
		"Development/.hidden",
	)
	checkPaths(t, s, "Development/", "Development/other/", "Development/pi/", "Development/.hidden")
	checkPaths(t, s, "development/pi/pack", "Development/pi/packages/")
	checkPaths(t, s, "dev/pi/readme", "Development/pi/README.md")
	checkPaths(t, s, "Development/pi/pkgs/tui", "Development/pi/packages/tui/")
	checkPaths(t, s, "", "Development/", "packages/")
	checkPaths(t, s, "^index .ts$", "Development/pi/packages/tui/src/index.ts")
	checkPaths(t, s, "'readme !test", "Development/pi/README.md")
}

func TestMatchPositions(t *testing.T) {
	s := searchTree(t, SearchOptions{}, "src/ChatViewModel.kt", "Développement/pi/x.md", "docs/a/notes.md", "a😀b/y.md")
	for q, want := range map[string][]int{"vm": {8, 12}, "dpx": {0, 14, 17}, "by": {3, 5}, "docs/nts": {0, 1, 2, 3, 4, 7, 9, 11}} {
		result := settled(t, s, q, 1)
		if len(result.Matches) == 0 || !slices.Equal(result.Matches[0].Marks, want) {
			t.Errorf("%s %v", q, result.Matches)
		}
	}
}

func TestSearchDeferAndCap(t *testing.T) {
	s := searchTree(
		t,
		SearchOptions{Defer: []string{"node_modules", "*.app"}, Exclude: []string{"temp"}},
		"node_modules/left-pad/index.js",
		"App.app/Contents/x",
		"src/a.ts",
		"temp/ignored",
		"dir/.git/hidden",
	)
	checkPaths(t, s, "index")
	checkPaths(t, s, "ignored")
	checkPaths(t, s, "hidden")
	checkPaths(t, s, "node", "node_modules/")
	checkPaths(t, s, "node_modules/", "node_modules/left-pad/")
	checkPaths(t, s, "index", "node_modules/left-pad/index.js")
	checkPaths(t, s, "Contents")
	maxEntries := 5
	limited := searchTree(t, SearchOptions{MaxEntries: &maxEntries}, ".cache/a/b/c", "x/y/z/w")
	result := settled(t, limited, "x/y/z", 1)
	if !result.Truncated || result.Scanned != maxEntries || len(result.Matches) != 1 {
		t.Fatal(result)
	}
}

func TestSearchOrder(t *testing.T) {
	s := searchTree(
		t,
		SearchOptions{},
		"Development/pi/apps/p2/DEV.md",
		"Development/other/src/dev.js",
		"Documents/notes.txt",
		"src/indexer.ts",
		"src/index.ts",
		"src/zindex.ts",
	)
	checkPaths(t, s, "Dev", "Development/", "Development/other/src/dev.js", "Development/pi/apps/p2/DEV.md")
	checkPaths(t, s, "index", "src/index.ts", "src/indexer.ts")
}
