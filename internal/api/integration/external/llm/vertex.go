package llm

import (
	"regexp"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const vertexAPI = "google-vertex"

var (
	vertexVersion = regexp.MustCompile(`(?:^|/)v[0-9]+(?:beta[0-9]*)?(?:/|$)`)
	googleLevelID = regexp.MustCompile(
		`gemini-3(?:\.[0-9]+)?-(?:pro|flash)|gemini-(?:[4-9]|[1-9][0-9]+)-|^gemini-flash(?:-lite)?-latest$|gemma-?4-`,
	)
)

func vertexBase(base string) string {
	if base == "" || strings.Contains(base, "{location}") {
		return "https://aiplatform.googleapis.com/v1/publishers/google"
	}
	if !vertexVersion.MatchString(base) {
		base += "/v1"
	}
	if !strings.HasSuffix(base, "/publishers/google") {
		base += "/publishers/google"
	}
	return base
}

func googleThinking(meta catalog.Model, id, level string, budgets catalog.ThinkingBudgets) object {
	if meta.ID != "" && !meta.Reasoning {
		return nil
	}
	if level == "" {
		level = "off"
	}
	enabled := level != "off"
	if meta.ID != "" {
		level = catalog.ClampLevel(meta.ThinkingLevels(), level)
	}
	if !enabled && meta.ID == "" {
		return nil
	}
	if mapped := meta.ThinkingLevelMap[level]; mapped != nil {
		level = *mapped
	}
	config := object{}
	if enabled && level != "off" {
		config["includeThoughts"] = true
	}
	if level == "off" {
		config["thinkingBudget"] = 0
		return config
	}
	useLevel := googleLevelID.MatchString(strings.ToLower(id))
	if meta.Compat != nil && meta.Compat.ThinkingConfig != "" {
		useLevel = meta.Compat.ThinkingConfig == "level"
	}
	if useLevel {
		config["thinkingLevel"] = strings.ToUpper(level)
		return config
	}
	budget, ok := budgets.Lookup(level)
	if !ok {
		budget = googleBudget(id, level)
	}
	config["thinkingBudget"] = budget
	return config
}

func googleBudget(id, level string) int {
	if !strings.Contains(id, "2.5-flash") && !strings.Contains(id, "2.5-pro") {
		return -1
	}
	switch level {
	case "minimal":
		if strings.Contains(id, "2.5-flash-lite") {
			return 512
		}
		return 128
	case "low":
		return 2048
	case "medium":
		return 8192
	default:
		if strings.Contains(id, "2.5-pro") {
			return 32768
		}
		return 24576
	}
}
