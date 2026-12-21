package extensions

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type ResourcePaths struct {
	Module      string `json:"-"`
	PromptPaths []string
	SkillPaths  []string
	ThemePaths  []string
}

func (s *Set) DiscoverResources(ctx context.Context, reason string) ([]ResourcePaths, []string) {
	if reason != "reload" {
		reason = "startup"
	}
	var result []ResourcePaths
	var notes []string
	for _, rt := range s.modules {
		if !slices.Contains(rt.events, "resources_discover") {
			continue
		}
		paths := ResourcePaths{Module: rt.file}
		lines, err := rt.call(ctx, object{"type": "resources_discover", "reason": reason}, &paths)
		notes = append(notes, lines...)
		if err != nil {
			notes = append(notes, fmt.Sprintf("resources from %s: %v", rt.file, err))
			continue
		}
		paths.PromptPaths = resolvePaths(rt.cwd, paths.PromptPaths)
		paths.SkillPaths = resolvePaths(rt.cwd, paths.SkillPaths)
		paths.ThemePaths = resolvePaths(rt.cwd, paths.ThemePaths)
		result = append(result, paths)
	}
	return result, notes
}

func resolvePaths(cwd string, paths []string) []string {
	var result []string
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
			home, err := os.UserHomeDir()
			if err != nil {
				continue
			}
			path = filepath.Join(home, strings.TrimLeft(path[1:], `/\`))
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		result = append(result, filepath.Clean(path))
	}
	return result
}
