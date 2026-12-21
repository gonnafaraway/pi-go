package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
)

var optionalColors = map[string]string{
	"scrollbarTrack":  "muted",
	"scrollbarThumb":  "text",
	"searchMatchBg":   "selectedBg",
	"searchMatchText": "text",
	"thinkingMax":     "thinkingXhigh",
}

// The embedded dark palette contains the complete list of Pi theme tokens.
var colorRoles = sync.OnceValues(func() ([]string, error) {
	raw, err := builtins.ReadFile("dark.json")
	if err != nil {
		return nil, err
	}
	var theme themeFile
	if err = json.Unmarshal(raw, &theme); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(theme.Colors)), nil
})

// A registered theme uses its declared name, even if its file has a different basename.
func declaredThemeName(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var header struct{ Name string }
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if json.Unmarshal(data, &header) != nil || strings.ContainsAny(header.Name, "/\\:") {
		return ""
	}
	return header.Name
}

func parsePalette(name string, data []byte) (palette, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for key, value := range fields {
		switch key {
		case "$schema", "name", "appearance", "vars", "colors", "export":
		default:
			return nil, fmt.Errorf("unknown theme field %q", key)
		}
		if string(value) == "null" {
			return nil, fmt.Errorf("empty theme field %q", key)
		}
	}
	var theme themeFile
	if err := json.Unmarshal(data, &theme); err != nil {
		return nil, err
	}
	if name == "" || strings.Contains(name, "/") || theme.Name != name {
		return nil, fmt.Errorf("invalid theme name %q", theme.Name)
	}
	if fields["appearance"] != nil && theme.Appearance != "dark" && theme.Appearance != "light" {
		return nil, fmt.Errorf("unknown theme appearance %q", theme.Appearance)
	}
	for key, value := range theme.Vars {
		if _, err := colorValue(value, theme.Vars); err != nil {
			return nil, fmt.Errorf("vars.%s: %w", key, err)
		}
	}
	for key, value := range theme.Export {
		if key != "pageBg" && key != "cardBg" && key != "infoBg" {
			return nil, fmt.Errorf("unknown export color %q", key)
		}
		if _, err := colorValue(value, theme.Vars); err != nil {
			return nil, fmt.Errorf("export.%s: %w", key, err)
		}
	}
	return theme.palette()
}

func (t themeFile) palette() (palette, error) {
	roles, err := colorRoles()
	if err != nil {
		return nil, err
	}
	p := make(palette, len(roles))
	for role, value := range t.Colors {
		if _, ok := slices.BinarySearch(roles, role); !ok {
			return nil, fmt.Errorf("unknown theme color %q", role)
		}
		color, err := colorValue(value, t.Vars)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", role, err)
		}
		p[role] = color
	}
	var missing []string
	for _, role := range roles {
		if _, ok := p[role]; ok {
			continue
		}
		if fallback, optional := optionalColors[role]; optional {
			p[role] = p[fallback]
			continue
		}
		missing = append(missing, role)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing theme colors: %s", strings.Join(missing, ", "))
	}
	return p, nil
}
