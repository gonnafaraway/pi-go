package packages

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type Selection struct {
	Files, Explicit []string
	Disabled        map[string]bool
}

func entryPoints(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{root}, nil
	}
	var manifest struct{ Pi *Resources }
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err == nil {
		if err = json.Unmarshal(raw, &manifest); err != nil {
			return nil, err
		}
		if manifest.Pi != nil && manifest.Pi.Extensions != nil {
			r, err := discover(root, declaration{})
			return r.Extensions, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, name := range []string{"index.ts", "index.js", "index.mjs", "index.cjs", "index.mts", "index.cts"} {
		file := filepath.Join(root, name)
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			return []string{file}, nil
		}
	}
	return nil, nil
}

func directoryEntries(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, d := range entries {
		name := d.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" || strings.HasSuffix(name, ".d.ts") {
			continue
		}
		if !d.IsDir() && !slices.Contains([]string{".ts", ".js", ".mjs", ".cjs", ".cts", ".mts"}, filepath.Ext(name)) {
			continue
		}
		paths, err := entryPoints(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		files = append(files, paths...)
	}
	return files, nil
}

// Extensions receives only the scopes that passed project trust.
func Extensions(dirs, explicit []string, disabled bool) (Selection, error) {
	result := Selection{Disabled: map[string]bool{"mcp": disabled, "tool-search": disabled, "codemode": disabled}}
	for _, root := range dirs {
		if disabled {
			break
		}
		dir, err := filepath.Abs(root)
		if err != nil {
			return result, err
		}
		files, err := directoryEntries(filepath.Join(dir, "extensions"))
		if err != nil {
			return result, err
		}
		cfg, err := read(dir)
		if err != nil {
			return result, err
		}
		var patterns []string
		if raw := cfg.raw["extensions"]; raw != nil {
			if err = json.Unmarshal(raw, &patterns); err != nil {
				return result, err
			}
		}
		for _, raw := range patterns {
			if raw == "" {
				continue
			}
			exclude := raw[0] == '-' || raw[0] == '!'
			exact := raw[0] == '+' || raw[0] == '-'
			if exclude || exact {
				raw = raw[1:]
			}
			if key, ok := strings.CutPrefix(raw, "builtin:"); ok {
				result.Disabled[key] = exclude
				continue
			}
			if raw == "" {
				continue
			}
			if strings.HasPrefix(raw, "~/") {
				home, err := os.UserHomeDir()
				if err != nil {
					return result, err
				}
				raw = filepath.Join(home, raw[2:])
			}
			if !filepath.IsAbs(raw) {
				raw = filepath.Join(dir, raw)
			}
			pattern := filepath.ToSlash(filepath.Clean(raw))
			if exclude {
				files = slices.DeleteFunc(files, func(file string) bool {
					name := filepath.ToSlash(file)
					if exact {
						return name == pattern
					}
					match, _ := doublestar.Match(pattern, name)
					return match || strings.HasPrefix(name, pattern+"/")
				})
				continue
			}
			paths := []string{raw}
			if !exact {
				paths, err = doublestar.FilepathGlob(raw, doublestar.WithNoFollow())
				if err != nil {
					return result, err
				}
			}
			for _, path := range paths {
				found, err := entryPoints(path)
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					return result, err
				}
				files = append(files, found...)
			}
		}
		result.Files = append(result.Files, files...)
	}
	for _, raw := range explicit {
		if key, ok := strings.CutPrefix(raw, "builtin:"); ok {
			if _, known := result.Disabled[key]; !known || key == "llama.cpp" {
				return result, fmt.Errorf("unsupported built-in extension %q", raw)
			}
			result.Disabled[key] = false
		} else {
			result.Explicit = append(result.Explicit, raw)
		}
	}
	return result, nil
}
