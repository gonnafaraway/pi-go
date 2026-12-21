package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func searchFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for file, body := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFindRootedGlob(t *testing.T) {
	root := searchFixture(t, map[string]string{
		"src/A.ts": "", "src/deep/x.ts": "", "pkg/src/d.ts": "", "lib/b.ts": "",
	})
	for pattern, want := range map[string]string{
		"src/*.ts": "src/A.ts", "./src/*.ts": "src/A.ts", "pkg/src/*.ts": "pkg/src/d.ts",
		"**/src/*.ts": "pkg/src/d.ts\nsrc/A.ts", "**/src/**/*.ts": "pkg/src/d.ts\nsrc/A.ts\nsrc/deep/x.ts",
		"src/a.ts": "src/A.ts", "SRC/A.ts": "No files found matching pattern",
		"src/{a,b}.ts": "src/A.ts", "src": "pkg/src/\nsrc/",
		filepath.ToSlash(filepath.Join(root, "lib", "*.ts")): "lib/b.ts",
	} {
		got, err := search(t.Context(), "find", args{Path: root, Pattern: pattern})
		if err != nil || got != want {
			t.Errorf("%s: %q, want %q (%v)", pattern, got, want, err)
		}
	}
	if runtime.GOOS == "windows" {
		got, err := search(t.Context(), "find", args{Path: root, Pattern: `src\**\*.ts`})
		if err != nil || got != "src/A.ts\nsrc/deep/x.ts" {
			t.Fatal(got, err)
		}
	}
}

func TestStandaloneFindIgnoreScopes(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := searchFixture(t, map[string]string{
		".gitignore": "# comment\n/root.txt\ncache/\n*.tmp\n",
		"root.txt":   "", "sub/root.txt": "", "cache/hidden.txt": "",
		"a/.gitignore": "ignored.txt\n!keep.tmp\n", "a/ignored.txt": "", "a/keep.tmp": "", "a/remove.tmp": "",
		"a/deep/.gitignore": "secret.txt\n", "a/deep/secret.txt": "", "a/deep/ignored.txt": "",
		"b/secret.txt": "", "b/ignored.txt": "",
	})
	got, err := search(t.Context(), "find", args{Path: root, Pattern: "*.{txt,tmp}"})
	if err != nil || got != "a/keep.tmp\nb/ignored.txt\nb/secret.txt\nsub/root.txt" {
		t.Fatal(got, err)
	}
}

func TestSearchLimit(t *testing.T) {
	root := searchFixture(t, map[string]string{"a.txt": "one\nhit\nthree\nhit\nend\n", "b.txt": "empty"})
	for _, tc := range []struct {
		name string
		args args
		want string
	}{
		{"find", args{Pattern: "*.txt", Limit: 2}, "a.txt\nb.txt"},
		{"find", args{Pattern: "*.txt", Limit: 1}, "a.txt\n\n[1 results limit reached. Use limit=2 for more, or refine pattern]"},
		{"grep", args{Pattern: "hit", Limit: 2, Context: 1}, "a.txt-1- one\na.txt:2: hit\na.txt-3- three\na.txt:4: hit\na.txt-5- end"},
		{"grep", args{Pattern: "hit", Limit: 1, Context: 2}, "a.txt-1- one\na.txt:2: hit\na.txt-3- three\na.txt-4- hit\n\n[1 matches limit reached. Use limit=2 for more, or refine pattern]"},
		{"grep", args{Pattern: "hit", Glob: "!./a.txt"}, "No matches found"},
		{"grep", args{Pattern: "^it$"}, "No matches found"},
		{"grep", args{Pattern: "^hit$", Glob: "./a.txt"}, "a.txt:2: hit\na.txt:4: hit"},
	} {
		tc.args.Path = root
		got, err := search(t.Context(), tc.name, tc.args)
		if err != nil || got != tc.want {
			t.Errorf("%s %+v got %q want %q (%v)", tc.name, tc.args, got, tc.want, err)
		}
	}
}

func TestGrepTruncatesOnlyDisplayedLines(t *testing.T) {
	prefix := strings.Repeat("x", 499)
	root := searchFixture(t, map[string]string{"file.txt": prefix + "😀hit\n"})
	got, err := search(t.Context(), "grep", args{Path: root, Pattern: "hit"})
	if err != nil || !strings.Contains(got, prefix+"... [truncated]") || !strings.Contains(got, "500 chars") {
		t.Fatal(got, err)
	}
}
