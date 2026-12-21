package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
)

// Preserve the unexpanded arguments for resource reloads.
type packageInputs struct {
	extensions      []string
	prompts, skills string
}

func registerProviders(ctx context.Context, o *env.Options, w io.Writer, loader extensions.Loader) error {
	if err := loadPackages(ctx, o, w); err != nil {
		return err
	}
	entries, err := loader.Providers(ctx, o.Extensions, !o.Offline, o.Registry.Remote)
	if err != nil {
		return err
	}
	if err := o.Registry.RegisterProviders(entries); err != nil {
		return err
	}
	return o.Registry.RegisterVirtualModels(loader.VirtualModels(o.Extensions))
}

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
		resources.ExtensionPackages = nil
	}
	o.ExtensionPackages = append(extra.ExtensionPackages, resources.ExtensionPackages...)
	o.Extensions = unique(append(append(extra.Extensions, resources.Extensions...), selected.Files...))
	o.ThemeFiles = nil
	if !o.NoThemes {
		o.ThemeFiles = append(extra.Themes, resources.Themes...)
		for _, dir := range o.ResourceDirs {
			files, err := themeSources(filepath.Join(dir, "themes"), false)
			if err != nil {
				return err
			}
			o.ThemeFiles = append(o.ThemeFiles, files...)
		}
	}
	for _, path := range o.ThemePaths {
		files, err := themeSources(path, true)
		if err != nil {
			return err
		}
		o.ThemeFiles = append(o.ThemeFiles, files...)
	}
	o.ThemeFiles = unique(o.ThemeFiles)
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

func themeSources(path string, explicit bool) ([]string, error) {
	info, err := os.Stat(path)
	if !explicit && os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json") {
			files = append(files, filepath.Join(path, entry.Name()))
		}
	}
	return files, nil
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
