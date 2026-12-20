package packages

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type (
	Resources struct {
		Extensions, Skills, Prompts, Themes []string
		ExtensionPackages                   []ExtensionPackage `json:"-"`
	}
	declaration struct {
		Source   string
		Autoload *bool
		Resources
	}
)

func (d *declaration) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &d.Source)
	}
	type plain declaration
	return json.Unmarshal(data, (*plain)(d))
}

func allowed(file string, filters []string) bool {
	if filters == nil {
		return true
	}
	if len(filters) == 0 {
		return false
	}
	keep := !slices.ContainsFunc(
		filters,
		func(v string) bool { return !strings.HasPrefix(v, "!") && !strings.HasPrefix(v, "-") },
	)
	for _, pattern := range filters {
		if pattern == "" {
			continue
		}
		exclude := pattern[0] == '!' || pattern[0] == '-'
		exact := pattern[0] == '+' || pattern[0] == '-'
		if exclude || exact {
			pattern = pattern[1:]
		}
		pattern = strings.TrimPrefix(pattern, "./")
		match := pattern == file
		if !exact {
			match, _ = doublestar.Match(pattern, file)
			match = match || strings.HasPrefix(file, strings.TrimSuffix(pattern, "/")+"/")
		}
		if match {
			keep = !exclude
		}
	}
	return keep
}

func discover(root string, d declaration) (Resources, error) {
	var r Resources
	info, err := os.Stat(root)
	if err != nil {
		return r, err
	}
	if !info.IsDir() {
		if allowed(filepath.Base(root), d.Extensions) {
			r.Extensions = []string{root}
		}
		return r, nil
	}
	var manifest struct{ Pi *Resources }
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err == nil {
		if err = json.Unmarshal(data, &manifest); err != nil {
			return r, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return r, err
	}
	// A metadata-only pi object still uses the conventional resource directories.
	if m := manifest.Pi; m == nil || (m.Extensions == nil && m.Skills == nil && m.Prompts == nil && m.Themes == nil) {
		manifest.Pi = &Resources{
			Extensions: []string{"extensions"},
			Skills:     []string{"skills"},
			Prompts:    []string{"prompts"},
			Themes:     []string{"themes"},
		}
	}
	m := manifest.Pi
	for _, item := range []struct {
		kind           string
		paths, filters []string
		dst            *[]string
	}{
		{"extensions", m.Extensions, d.Extensions, &r.Extensions}, {"skills", m.Skills, d.Skills, &r.Skills}, {"prompts", m.Prompts, d.Prompts, &r.Prompts}, {"themes", m.Themes, d.Themes, &r.Themes},
	} {
		var excludes []string
		var files []string
		for _, pattern := range item.paths {
			if strings.HasPrefix(pattern, "!") {
				excludes = append(excludes, pattern)
				continue
			}
			pattern = strings.TrimPrefix(pattern, "./")
			if !filepath.IsLocal(pattern) || strings.Contains(pattern, "\\") {
				return r, fmt.Errorf("unsafe resource path %q", pattern)
			}
			matches, err := doublestar.Glob(os.DirFS(root), pattern, doublestar.WithNoFollow())
			if err != nil {
				return r, err
			}
			for _, name := range matches {
				path := filepath.Join(root, name)
				stat, err := os.Stat(path)
				if err != nil {
					return r, err
				}
				if !stat.IsDir() {
					files = append(files, name)
					continue
				}
				patterns := map[string][]string{
					"extensions": {"*.{js,ts,mjs,cjs,mts,cts}", "*/index.{ts,js,mjs,cjs}"},
					"skills":     {"**/SKILL.md"},
					"prompts":    {"*.md"},
					"themes":     {"*.json"},
				}
				for _, glob := range patterns[item.kind] {
					nested, err := doublestar.Glob(
						os.DirFS(path),
						glob,
						doublestar.WithNoFollow(),
						doublestar.WithFilesOnly(),
					)
					if err != nil {
						return r, err
					}
					for _, v := range nested {
						files = append(files, filepath.ToSlash(filepath.Join(name, v)))
					}
				}
			}
		}
		for _, file := range files {
			if !allowed(file, excludes) || !allowed(file, item.filters) || strings.HasSuffix(file, ".d.ts") {
				continue
			}
			path := filepath.Join(root, file)
			if !slices.Contains(*item.dst, path) {
				*item.dst = append(*item.dst, path)
			}
		}
	}
	return r, nil
}
