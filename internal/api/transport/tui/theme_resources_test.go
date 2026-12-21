package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestUpstreamDiscoveredTheme(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	file := filepath.Join(
		root,
		"packages",
		"coding-agent",
		"examples",
		"extensions",
		"dynamic-resources",
		"dynamic.json",
	)
	s := queuedScreen(t)
	s.options.Theme = "dynamic-resources"
	s.themeFiles = func() []string { return []string{file} }
	s.syncThemeFiles()
	if s.watcher != nil {
		defer s.watcher.cancel()
	}
	if choices := s.themeChoices(); !slices.Contains(choices, "dynamic-resources") ||
		slices.Contains(choices, "dynamic") {
		t.Fatal(choices)
	}
	if s.status != "" || s.colors["accent"] != "#8abeb7" || s.watcher == nil || s.watcher.path != file {
		t.Fatalf("status=%s accent=%s watcher=%v", s.status, s.colors["accent"], s.watcher)
	}
}
