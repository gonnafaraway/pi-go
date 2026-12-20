package agent

import (
	"slices"
	"strings"
)

// PromptSections preserves Pi's render order in JSON and in model requests.
// Each non-empty section except the preamble includes its surrounding tags.
type PromptSections struct {
	Preamble       string `json:"preamble"`
	Tools          string `json:"tools,omitempty"`
	Rules          string `json:"rules,omitempty"`
	Docs           string `json:"docs,omitempty"`
	Addendum       string `json:"addendum,omitempty"`
	ProjectContext string `json:"project_context,omitempty"`
	Skills         string `json:"skills,omitempty"`
	Model          string `json:"model,omitempty"`
	CWD            string `json:"cwd,omitempty"`
}

func (p PromptSections) Text() string {
	parts := []string{p.Preamble, p.Tools, p.Rules, p.Docs, p.Addendum, p.ProjectContext, p.Skills, p.Model, p.CWD}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "\n\n")
}

// Keep transcript-only sections, such as extension instructions. The current
// session owns model identity, working directory and tool permissions.
func (s *SystemState) RemoveRuntimeSections() {
	for _, name := range []string{"preamble", "tools", "rules", "docs", "addendum", "project_context", "skills", "model", "cwd"} {
		s.sections.set(name, nil)
	}
}
