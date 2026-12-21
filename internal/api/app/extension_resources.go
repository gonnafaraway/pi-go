package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (r *sessionRuntime) Commands() []resources.Command { return r.current.commands }
func (r *sessionRuntime) ThemeFiles() []string          { return slices.Clone(r.current.themes) }

// Start from the trusted configuration on every discovery. A path returned by
// the previous session must not survive when a handler stops returning it.
func (r *sessionRuntime) discoverResources(ctx context.Context, c *chat.Chat, reason string) bool {
	current := r.current
	paths, notes := current.hooks.DiscoverResources(ctx, reason)
	for _, note := range notes {
		_, _ = fmt.Fprintln(r.stderr, note)
	}
	if len(paths) == 0 && current.library == current.baseLibrary {
		return false
	}
	lib := current.baseLibrary.Clone()
	themes := slices.Clone(current.options.ThemeFiles)
	for _, item := range paths {
		if current.options.NoPrompts {
			item.PromptPaths = nil
		}
		if current.options.NoSkills {
			item.SkillPaths = nil
		}
		if err := lib.AddExtension(item.Module, item.PromptPaths, item.SkillPaths); err != nil {
			_, _ = fmt.Fprintf(r.stderr, "resources from %s: %v\n", item.Module, err)
		}
		if current.options.NoThemes {
			continue
		}
		for _, path := range item.ThemePaths {
			files, err := themeSources(path, true)
			if err != nil {
				_, _ = fmt.Fprintf(r.stderr, "theme from %s: %v\n", item.Module, err)
				continue
			}
			themes = append(themes, files...)
		}
	}
	current.library = lib
	current.themes = unique(themes)
	current.commands = append(current.hooks.Commands(), lib.Commands()...)
	c.SetExpander(lib.Expand)
	return true
}
