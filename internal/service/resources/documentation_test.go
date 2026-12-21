package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentationPaths(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_PACKAGE_DIR", root)
	t.Chdir(t.TempDir())
	actual := Documentation()
	for _, target := range []string{"README.md", "docs", "examples"} {
		if !strings.Contains(actual, filepath.Join(root, target)) {
			t.Error(actual)
		}
	}
	if err := os.WriteFile("README.md", []byte("project instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", ".", root + "\n</docs>"} {
		if got := documentationFor(dir); !strings.Contains(got, "github.com/gonnafaraway/pi-go/blob/main/README.md") {
			t.Fatalf("untrusted docs in %q: %s", dir, got)
		}
	}
}
