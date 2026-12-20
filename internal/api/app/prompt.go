package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
)

func section(name, body string) string {
	if body == "" {
		return ""
	}
	return "<" + name + ">\n" + body + "\n</" + name + ">"
}

func modelSection(m catalog.Model) string {
	name, details := m.Name, "provider: "+m.Provider
	if name == "" || name == m.ID {
		name = m.ID
	} else {
		details = "id: " + m.ID + ", " + details
	}
	return section("model", fmt.Sprintf("You are powered by the model %s (%s).", name, details))
}

func promptRules(tools []agent.Tool, has map[string]bool) string {
	var rules []string
	seen := make(map[string]bool)
	add := func(rule string) {
		rule = strings.TrimSpace(rule)
		if rule != "" && !seen[rule] {
			rules = append(rules, "- "+rule)
			seen[rule] = true
		}
	}
	if !has["grep"] && !has["find"] && !has["ls"] {
		switch {
		case has["bash"] && has["powershell"]:
			add("Use bash or PowerShell for file operations like listing, searching, and finding files")
		case has["powershell"]:
			add("Use PowerShell for file operations like listing, searching, and finding files")
		case has["bash"]:
			add("Use bash for file operations like ls, rg, find")
		}
	}
	for _, tool := range tools {
		for _, rule := range tool.PromptGuidelines {
			add(rule)
		}
	}
	add("Be concise in your responses")
	add("Show file paths clearly when working with files")
	return strings.Join(rules, "\n")
}

func buildPrompt(o env.Options, tools []agent.Tool, cwd, instructions, skills, discovery string) agent.PromptSections {
	p := agent.PromptSections{Preamble: o.System, CWD: section("cwd", filepath.ToSlash(cwd))}
	has := make(map[string]bool, len(tools))
	var listed []string
	for _, tool := range tools {
		has[tool.Name] = true
		if snippet := strings.Join(strings.Fields(tool.PromptSnippet), " "); snippet != "" {
			listed = append(listed, "- "+tool.Name+": "+snippet)
		}
	}
	if p.Preamble == "" {
		p.Preamble = "You are a coding assistant running inside pi, a coding agent harness. Help users inspect files, run commands, and modify code."
		if len(listed) == 0 {
			listed = append(listed, "(none)")
		}
		p.Tools = section("tools", strings.Join(listed, "\n")+"\n\nAdditional tools may be available.")
		p.Rules = section("rules", promptRules(tools, has))
		p.Docs = section(
			"docs",
			"For questions about pi-go itself, see https://github.com/gonnafaraway/pi-go#readme and docs/port.md in the pi-go repository.",
		)
	}
	addendum := o.Append
	if discovery != "" {
		addendum = strings.TrimSpace(addendum + "\n\n" + discovery)
	}
	p.Addendum = section("addendum", addendum)
	p.ProjectContext = section("project_context", strings.TrimSpace(instructions))
	if has["read"] || has["bash"] {
		p.Skills = section("skills", strings.TrimSpace(skills))
	}
	return p
}
