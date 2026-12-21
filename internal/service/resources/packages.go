package resources

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
)

// PackageOptions groups the discovery inputs and expanded resource paths.
// It contains neither model credentials nor session state.
type PackageOptions struct {
	AgentDir                                             string
	ResourceDirs, Extensions, ThemeFiles, ThemePaths     []string
	ExtensionPackages                                    []packages.ExtensionPackage
	DisabledBuiltins                                     map[string]bool
	Prompts, Skills                                      string
	Offline, NoExtensions, NoPrompts, NoSkills, NoThemes bool
}

func LoadPackages(ctx context.Context, o *PackageOptions, w io.Writer) error {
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
	o.Extensions = UniquePaths(append(append(extra.Extensions, resources.Extensions...), selected.Files...))
	o.ThemeFiles = nil
	if !o.NoThemes {
		o.ThemeFiles = append(extra.Themes, resources.Themes...)
		for _, dir := range o.ResourceDirs {
			files, err := ThemeSources(filepath.Join(dir, "themes"), false)
			if err != nil {
				return err
			}
			o.ThemeFiles = append(o.ThemeFiles, files...)
		}
	}
	for _, path := range o.ThemePaths {
		files, err := ThemeSources(path, true)
		if err != nil {
			return err
		}
		o.ThemeFiles = append(o.ThemeFiles, files...)
	}
	o.ThemeFiles = UniquePaths(o.ThemeFiles)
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

func ThemeSources(path string, explicit bool) ([]string, error) {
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
	return strings.Join(UniquePaths(append(paths, filepath.SplitList(others)...)), string(os.PathListSeparator))
}

func UniquePaths(paths []string) []string {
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
