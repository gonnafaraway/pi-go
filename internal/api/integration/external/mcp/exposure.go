package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

var propertyName = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

func declarable(schema any) bool {
	switch v := schema.(type) {
	case map[string]any:
		if fields, ok := v["properties"].(map[string]any); ok {
			for k := range fields {
				if !propertyName.MatchString(k) {
					return false
				}
			}
		}
		for _, nested := range v {
			if !declarable(nested) {
				return false
			}
		}
	case []any:
		for _, nested := range v {
			if !declarable(nested) {
				return false
			}
		}
	}
	return true
}

type (
	rule  struct{ pattern, exposure string }
	rules []rule
)

func validExposure(name string) bool {
	return slices.Contains([]string{"", "direct", "hidden", "deferred", "codemode", "codemode-deferred"}, name)
}

func (r *rules) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return fmt.Errorf("expected toolExposure object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		var value string
		if err = dec.Decode(&value); err != nil {
			return err
		}
		if !validExposure(value) || value == "" {
			return fmt.Errorf("invalid tool exposure %q", value)
		}
		*r = append(*r, rule{fmt.Sprint(key), value})
	}
	_, err := dec.Token()
	return err
}

func wildcard(pattern, name string) bool {
	re := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$"
	ok, _ := regexp.MatchString(re, name)
	return ok
}

func (r rules) mode(name, base string) string {
	for _, v := range r {
		if v.pattern == name {
			return v.exposure
		}
	}
	for _, v := range r {
		if wildcard(v.pattern, name) {
			return v.exposure
		}
	}
	if base == "" {
		return "codemode"
	}
	return base
}

func (s *Set) DiscoveryPrompt(pending ...string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	lines := slices.Clone(pending)
	for name, mode := range s.exposure {
		if mode == "direct" {
			continue
		}
		namespace, _, _ := strings.Cut(strings.TrimPrefix(name, "mcp__"), "__")
		summary, _, _ := strings.Cut(s.bindings[name].server.description, "\n")
		if mode == "deferred" {
			mode = "tool_search"
		} else {
			mode = "codemode"
		}
		lines = append(lines, strings.TrimSpace(namespace+" ("+mode+") "+summary))
	}
	slices.Sort(lines)
	return "\n<mcp_servers>\n" + strings.Join(slices.Compact(lines), "\n") + "\n</mcp_servers>"
}

// Select narrows the callable set before extensions and script runtimes see it.
func (s *Set) Select(include, exclude []string) (map[string]string, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.include, s.exclude = slices.Clone(include), slices.Clone(exclude)
	s.defs = slices.Clone(s.defs)
	return s.filter(include, exclude)
}

func (s *Set) filter(include, exclude []string) (map[string]string, bool, bool) {
	matches := agent.MatchTool
	indirect := map[string]string{}
	var script, search bool
	s.defs = slices.DeleteFunc(s.defs, func(t agent.Tool) bool {
		mode, ok := s.exposure[t.Name]
		if !ok {
			if !resourceTool(t.Name) {
				return false
			}
			mode = "direct"
		}
		if len(include) > 0 && !matches(include, t.Name) || matches(exclude, t.Name) {
			delete(s.bindings, t.Name)
			delete(s.exposure, t.Name)
			return true
		}
		if mode != "direct" {
			indirect[t.Name] = mode
			if mode == "deferred" {
				search = true
			} else {
				script = true
			}
		}
		return false
	})
	return indirect, script && (s.auto == nil || *s.auto), search
}
