package catalog

import "slices"

// ClampLevel selects the next supported level, falling back to the highest available.
func ClampLevel(levels []string, level string) string {
	if len(levels) == 0 {
		return "off"
	}
	order := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	for _, v := range order[max(0, slices.Index(order, level)):] {
		if slices.Contains(levels, v) {
			return v
		}
	}
	return levels[len(levels)-1]
}

// AnthropicLevels derives supported levels from the pinned provider metadata.
func AnthropicLevels(provider, id string) []string {
	m, ok := Lookup(provider, id)
	if !ok || !m.Reasoning {
		return []string{"off"}
	}
	var result []string
	for _, level := range []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"} {
		mapped, exists := m.ThinkingLevelMap[level]
		if exists && mapped == nil || !exists && (level == "max" || level == "xhigh") {
			continue
		}
		result = append(result, level)
	}
	if len(result) == 0 {
		return []string{"off"}
	}
	return result
}
