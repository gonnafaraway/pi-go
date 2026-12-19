package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
)

func loadPackages(ctx context.Context, o *env.Options, w io.Writer) error {
	selected, err := packages.Extensions(o.ResourceDirs, o.Extensions, o.NoExtensions)
	if err != nil {
		return err
	}
	o.DisabledBuiltins = selected.Disabled
	resources, err := packages.Load(ctx, o.ResourceDirs, nil, o.Offline, w)
	if err != nil {
		return err
	}
	extra, err := packages.Explicit(ctx, o.AgentDir, selected.Explicit, o.Offline)
	if err != nil {
		return err
	}
	if o.NoExtensions {
		resources.Extensions = nil
	}
	o.Extensions = unique(append(append(extra.Extensions, resources.Extensions...), selected.Files...))
	o.ThemeFiles = unique(append(extra.Themes, resources.Themes...))
	resources.Skills = append(extra.Skills, resources.Skills...)
	resources.Prompts = append(extra.Prompts, resources.Prompts...)
	if !o.NoPrompts {
		o.Prompts = joinPaths(resources.Prompts, o.Prompts)
	}
	if !o.NoSkills {
		o.Skills = joinPaths(resources.Skills, o.Skills)
	}
	return nil
}
func joinPaths(paths []string, others string) string {
	return strings.Join(unique(append(paths, filepath.SplitList(others)...)), string(os.PathListSeparator))
}
func unique(paths []string) []string {
	var result []string
	seen := map[string]bool{}
	for _, p := range paths {
		if p != "" && !seen[p] {
			result = append(result, p)
			seen[p] = true
		}
	}
	return result
}
