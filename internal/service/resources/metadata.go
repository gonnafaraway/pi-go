package resources

import (
	"fmt"
	"html"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

type frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Hidden      bool   `yaml:"disable-model-invocation"`
}

type Source struct {
	BaseDir string `json:"baseDir,omitempty"`
	Source  string `json:"source"`
	Scope   string `json:"scope"`
	Origin  string `json:"origin"`
	Path    string `json:"path"`
}

type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	SourceInfo  Source `json:"sourceInfo"`
	hidden      bool
}

type Index struct {
	Library
	commands map[string]Command
	dir      string
}

func within(root, path string) bool {
	if root == "" {
		return false
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, path)
	return err == nil && filepath.IsLocal(rel)
}

func (i *Index) add(name, file, body string, meta frontmatter, skill bool) {
	path, err := filepath.Abs(file)
	if err != nil {
		path = file
	}
	source := Source{Source: "cli", Scope: "temporary", Origin: "top-level", Path: path}
	switch {
	case within(i.dir, path):
		source.Scope = "user"
		source.Source = "local"
	case within(".pi", path):
		source.Scope = "project"
		source.Source = "local"
	}
	kind := "prompt"
	if skill {
		kind = "skill"
	}
	i.Library["/"+name] = body
	i.commands[name] = Command{
		Name:        name,
		Description: meta.Description,
		Source:      kind,
		SourceInfo:  source,
		hidden:      meta.Hidden,
	}
}

func (i *Index) Clone() *Index {
	return &Index{Library: maps.Clone(i.Library), commands: maps.Clone(i.commands), dir: i.dir}
}

// AddExtension loads one extension's files as a unit. Keep commands that were
// already selected by the user or discovered by an earlier extension.
func (i *Index) AddExtension(module string, prompts, skills []string) error {
	extra, err := loadPaths(prompts, skills, i.dir)
	if err != nil {
		return err
	}
	path, err := filepath.Abs(module)
	if err != nil {
		return err
	}
	label := "extension:" + strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	for name, cmd := range extra.commands {
		if _, ok := i.commands[name]; ok {
			continue
		}
		cmd.SourceInfo = Source{
			Path:    cmd.SourceInfo.Path,
			Source:  label,
			Scope:   "temporary",
			Origin:  "top-level",
			BaseDir: filepath.Dir(path),
		}
		i.Library["/"+name] = extra.Library["/"+name]
		i.commands[name] = cmd
	}
	return nil
}

func (i *Index) Commands() []Command {
	result := make([]Command, 0, len(i.commands))
	for _, name := range slices.Sorted(maps.Keys(i.commands)) {
		result = append(result, i.commands[name])
	}
	return result
}

func (i *Index) SkillPrompt() string {
	var s strings.Builder
	for _, cmd := range i.Commands() {
		if cmd.Source != "skill" || cmd.hidden {
			continue
		}
		if s.Len() == 0 {
			s.WriteString("\n\nLoad a skill's file when the task matches its description.\n<available_skills>\n")
		}
		_, _ = fmt.Fprintf(
			&s,
			"  <skill><name>%s</name><description>%s</description><location>%s</location></skill>\n",
			html.EscapeString(strings.TrimPrefix(cmd.Name, "skill:")),
			html.EscapeString(cmd.Description),
			html.EscapeString(cmd.SourceInfo.Path),
		)
	}
	if s.Len() > 0 {
		s.WriteString("</available_skills>")
	}
	return s.String()
}
