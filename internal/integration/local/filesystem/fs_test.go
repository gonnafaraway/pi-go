package filesystem

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveDoesNotFollowLink(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "alias")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	if err := RemovePath(link, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}
