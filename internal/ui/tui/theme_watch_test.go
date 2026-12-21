package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStrictThemeSchema(t *testing.T) {
	for _, change := range []func(*themeFile){
		func(f *themeFile) { delete(f.Colors, "accent") },
		func(f *themeFile) { f.Appearance = "unknown" },
		func(f *themeFile) { f.Vars["unused"] = 256 },
		func(f *themeFile) { f.Export["sideBar"] = 0 },
		func(f *themeFile) { f.Colors["accennt"] = "" },
		func(f *themeFile) { f.Colors["text"] = "oklch(90% 20% 45deg)" },
		func(f *themeFile) { f.Vars["circle"] = "circle" },
	} {
		if _, err := parsePalette("mine", customTheme(t, change)); err == nil {
			t.Fatal("invalid theme accepted")
		}
	}
	palette, err := parsePalette("mine", customTheme(t, func(f *themeFile) {
		for key := range optionalColors {
			delete(f.Colors, key)
		}
		f.Colors["accent"] = "OKHSL(295deg 50% 67%)"
	}))
	if err != nil || palette["accent"] != "#a798d7" {
		t.Fatal(palette, err)
	}
	for key, fallback := range optionalColors {
		if palette[key] != palette[fallback] {
			t.Fatal(key, fallback)
		}
	}
}

func TestThemeReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mine.json")
	w := &themeWatcher{name: "mine", path: path}
	if w.poll() != nil {
		t.Fatal("read missing file")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w.poll() != nil {
		t.Fatal("applied incomplete file")
	}
	for _, color := range []string{"#abcdef", "#eeeeee"} {
		raw := customTheme(t, func(f *themeFile) { f.Colors["accent"] = color })
		tmp := filepath.Join(dir, "save.json")
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
		if p := w.poll(); p["accent"] != color || w.poll() != nil {
			t.Fatal("missed or duplicated replacement", p)
		}
	}
	s := &screen{watcher: &themeWatcher{}, colors: palette{"accent": "before"}}
	_, _ = s.Update(themeUpdate{source: w, colors: palette{"accent": "stale"}})
	if s.colors["accent"] != "before" {
		t.Fatal("inactive watcher replaced the new palette")
	}
}
