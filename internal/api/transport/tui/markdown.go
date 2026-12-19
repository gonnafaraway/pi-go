package tui

import (
	"regexp"
	"strings"
)

var inlineMarkdown = regexp.MustCompile("`[^`\n]+`|\\*\\*[^*\n]+\\*\\*")

func (p palette) markdown(text string) string {
	lines := strings.Split(text, "\n")
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if fence == "" {
				fence = trimmed[:3]
			} else if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			lines[i] = p.style("mdCodeBlockBorder").Render(line)
			continue
		}
		if fence != "" {
			lines[i] = p.style("mdCodeBlock").Render(line)
			continue
		}
		if title := strings.TrimLeft(trimmed, "#"); len(title) < len(trimmed) && strings.HasPrefix(title, " ") {
			lines[i] = p.style("mdHeading").Bold(true).Render(line)
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			lines[i] = p.style("mdQuote").Italic(true).Render(line)
			continue
		}
		lines[i] = inlineMarkdown.ReplaceAllStringFunc(line, func(s string) string {
			if strings.HasPrefix(s, "`") {
				return p.style("mdCode").Render(s[1 : len(s)-1])
			}
			return p.style("text").Bold(true).Render(s[2 : len(s)-2])
		})
	}
	return strings.Join(lines, "\n")
}
