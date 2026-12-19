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
	explicit := o.Extensions
	if o.NoExtensions {
		explicit = nil
	}
	resources, err := packages.Load(ctx, o.ResourceDirs, explicit, o.Offline, w)
	if err != nil {
		return err
	}
	o.ThemeFiles = resources.Themes
	if !o.NoExtensions {
		o.Extensions = unique(resources.Extensions)
	}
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
