package coding

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
)

func TestThemeSources(t *testing.T) {
	dir := t.TempDir()
	themes := filepath.Join(dir, "themes")
	if err := os.Mkdir(themes, 0o700); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(themes, "one.json")
	second := filepath.Join(themes, "two.json")
	for _, file := range []string{first, second, filepath.Join(themes, "skip.txt")} {
		if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := config.Options{
		AgentDir:     dir,
		ResourceDirs: []string{dir},
		NoThemes:     true,
		Offline:      true,
		ThemePaths:   []string{second},
	}
	if err := loadPackages(
		t.Context(),
		&o,
		io.Discard,
	); err != nil ||
		!slices.Equal(o.ThemeFiles, []string{second}) {
		t.Fatal(o.ThemeFiles, err)
	}
	o.ThemePaths = []string{themes}
	if err := loadPackages(
		t.Context(),
		&o,
		io.Discard,
	); err != nil ||
		!slices.Equal(o.ThemeFiles, []string{first, second}) {
		t.Fatal(o.ThemeFiles, err)
	}
}
