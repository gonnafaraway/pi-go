package tools

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type searchGlob struct {
	pattern                                 string
	absolute, baseOnly, ignoreCase, negated bool
}

func parseGlob(pattern string, find bool) (searchGlob, error) {
	var g searchGlob
	if find {
		pattern = filepath.ToSlash(pattern)
		g.absolute = filepath.IsAbs(filepath.FromSlash(pattern))
	} else {
		pattern, g.negated = strings.CutPrefix(pattern, "!")
	}
	for strings.HasPrefix(pattern, "./") {
		pattern = strings.TrimPrefix(pattern, "./")
	}
	g.baseOnly = !strings.Contains(pattern, "/")
	if !find {
		pattern = strings.TrimPrefix(pattern, "/")
	}
	if strings.HasSuffix(pattern, "/**") {
		pattern += "/*"
	}
	if !doublestar.ValidatePattern(pattern) {
		return g, fmt.Errorf("invalid glob %q", pattern)
	}
	g.pattern = pattern
	g.ignoreCase = find && pattern == strings.ToLower(pattern)
	return g, nil
}

func (g searchGlob) matches(file, rel, name string) bool {
	if g.pattern == "" {
		return true
	}
	candidate := rel
	switch {
	case g.absolute:
		candidate = filepath.ToSlash(file)
	case g.baseOnly:
		candidate = name
	}
	if g.ignoreCase {
		candidate = strings.ToLower(candidate)
	}
	return doublestar.MatchUnvalidated(g.pattern, candidate) != g.negated
}
