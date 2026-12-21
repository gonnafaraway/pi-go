package tui

import "testing"

func TestPalette(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  string
	}{{"okhsl(295 50% 67%)", "#a798d7"}, {"okhsl(231 57% 65%)", "#5fa8cc"}, {"oklch(100% 0 0)", "#ffffff"}, {float64(39), "39"}, {"a", "#abc"}} {
		got, err := colorValue(tc.value, map[string]any{"a": "b", "b": "#abc"})
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := colorValue("a", map[string]any{"a": "b", "b": "a"}); err == nil {
		t.Fatal("cycle")
	}
	for _, dark := range []bool{false, true} {
		p, err := loadPalette(t.TempDir(), "light/dark", dark)
		if err != nil || p["accent"] == "" {
			t.Fatal(p, err)
		}
	}
}
