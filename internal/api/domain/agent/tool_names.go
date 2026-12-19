package agent

import (
	"regexp"
	"strings"
)

// MatchTool treats only '*' as a wildcard. Punctuation in provider names is literal.
func MatchTool(patterns []string, name string) bool {
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == name {
			return true
		}
		if strings.Contains(pattern, "*") {
			expr := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$"
			if ok, _ := regexp.MatchString(expr, name); ok {
				return true
			}
		}
	}
	return false
}
