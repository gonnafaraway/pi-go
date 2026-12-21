package config

import (
	"errors"
	"slices"
	"strings"
)

func isModifier(name string) bool {
	return strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-")
}

func onlyModifiers(items []string) bool {
	return !slices.ContainsFunc(items, func(name string) bool { return !isModifier(name) })
}

func modifiedTools(base string, modifiers []string) []string {
	result := []string{}
	if base != "" {
		result = strings.Split(base, ",")
	}
	for _, entry := range modifiers {
		name := entry[1:]
		if entry[0] == '-' {
			result = slices.DeleteFunc(result, func(t string) bool { return t == name })
		} else if name != "" && !slices.Contains(result, name) {
			result = append(result, name)
		}
	}
	return result
}

func (o *Options) configureTools(defaults []string, explicit bool) error {
	base := "read,bash,edit,write"
	if defaults != nil {
		base = toolList(defaults)
	}
	if o.NoBuiltinTools || o.NoTools {
		base = ""
	}
	if !explicit {
		o.Tools = base
		return nil
	}
	entries := []string{}
	for _, word := range strings.Split(o.Tools, ",") {
		if name := strings.TrimSpace(word); name != "" {
			entries = append(entries, name)
		}
	}
	if slices.ContainsFunc(entries, isModifier) {
		if !onlyModifiers(entries) {
			return errors.New("tool names cannot be mixed with modifiers")
		}
		for _, name := range entries {
			if len(name) == 1 || strings.Contains(name, "*") {
				return errors.New("tool modifiers need exact names")
			}
		}
		removed := map[string]bool{}
		for _, entry := range entries {
			removed[entry[1:]] = entry[0] == '-'
		}
		for _, entry := range entries {
			if name := entry[1:]; removed[name] {
				o.Exclude += "," + name
				delete(removed, name)
			}
		}
		entries = modifiedTools(base, entries)
		if o.NoTools {
			o.ToolAllowlist = entries
		}
	} else {
		o.ToolAllowlist = entries
	}
	o.Tools = strings.Join(entries, ",")
	if len(entries) > 0 && o.NoTools {
		o.NoTools = false
		if !slices.ContainsFunc(entries, func(name string) bool {
			return strings.HasPrefix(name, "mcp__") || strings.Contains(name, "mcp_resource") || name == "*"
		}) {
			o.NoMCP = true
		}
	}
	return nil
}
