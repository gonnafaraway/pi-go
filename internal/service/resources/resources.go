// Package resources loads explicit Markdown prompts and skills.
package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Library map[string]string

func Load(prompts, skills, agentDir string) (*Index, error) {
	return loadPaths(filepath.SplitList(prompts), filepath.SplitList(skills), agentDir)
}

func loadPaths(prompts, skills []string, agentDir string) (*Index, error) {
	lib := &Index{Library: Library{}, commands: map[string]Command{}, dir: agentDir}
	for _, dir := range prompts {
		files, err := filepath.Glob(filepath.Join(dir, "*.md"))
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(dir, ".md") {
			files = []string{dir}
		}
		for _, file := range files {
			text, meta, err := body(file)
			if err != nil {
				return nil, err
			}
			name := strings.TrimSuffix(filepath.Base(file), ".md")
			lib.add(name, file, text, meta, false)
		}
	}
	for _, dir := range skills {
		files, err := filepath.Glob(filepath.Join(dir, "*", "SKILL.md"))
		if err != nil {
			return nil, err
		}
		if filepath.Base(dir) == "SKILL.md" {
			files = []string{dir}
		} else if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
			files = []string{filepath.Join(dir, "SKILL.md")}
		}
		for _, file := range files {
			text, meta, err := body(file)
			if err != nil {
				return nil, err
			}
			base, err := filepath.Abs(filepath.Dir(file))
			if err != nil {
				return nil, err
			}
			name := meta.Name
			if name == "" {
				name = filepath.Base(base)
			}
			lib.add("skill:"+name, file, text, meta, true)
		}
	}
	return lib, nil
}

func body(file string) (string, frontmatter, error) {
	var meta frontmatter
	b, err := os.ReadFile(file)
	if err != nil {
		return "", meta, err
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(s, "---\n"); ok {
		if raw, after, found := strings.Cut(rest, "\n---\n"); found {
			if err := yaml.Unmarshal([]byte(raw), &meta); err != nil {
				return "", meta, fmt.Errorf("%s: %w", file, err)
			}
			s = after
		}
	}
	s = strings.TrimSpace(s)
	if meta.Description == "" {
		first, _, _ := strings.Cut(s, "\n")
		chars := []rune(first)
		if len(chars) > 60 {
			first = string(chars[:60]) + "..."
		}
		meta.Description = first
	}
	return s, meta, nil
}

func arguments(line string) []string {
	var result []string
	for line != "" {
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if line[0] == '\'' || line[0] == '"' {
			quote := line[0]
			var arg strings.Builder
			i := 1
			for ; i < len(line) && line[i] != quote; i++ {
				if line[i] == '\\' && i+1 < len(line) && line[i+1] == quote {
					i++
				}
				arg.WriteByte(line[i])
			}
			if i < len(line) {
				result = append(result, arg.String())
				line = line[i+1:]
				continue
			}
		}
		token, rest, _ := strings.Cut(line, " ")
		result = append(result, token)
		line = rest
	}
	return result
}

// Expand reads skills at invocation time, including those registered by extensions.
// Completion preferences do not disable explicit /skill:name calls.
func (i *Index) Expand(input string) string {
	if !strings.HasPrefix(input, "/skill:") {
		return i.Library.Expand(input)
	}
	command, args, _ := strings.Cut(input, " ")
	skill, ok := i.commands[strings.TrimPrefix(command, "/")]
	if !ok || skill.Source != "skill" {
		return input
	}
	path := skill.SourceInfo.Path
	content, _, err := body(path)
	if err != nil {
		return input
	}
	name := strings.TrimPrefix(command, "/skill:")
	block := fmt.Sprintf(
		"<skill name=%q location=\"%s\">\nReferences are relative to %s.\n\n%s\n</skill>",
		name,
		path,
		filepath.Dir(path),
		content,
	)
	if args = strings.TrimSpace(args); args != "" {
		block += "\n\n" + args
	}
	return block
}

var placeholder = regexp.MustCompile(`\$(ARGUMENTS|@|[0-9]+|\{(@|[0-9]+)(:-[^}]*|:[0-9]+(:[0-9]+)?)?\})`)

func (l Library) Expand(input string) string {
	name, line, _ := strings.Cut(input, " ")
	template, ok := l[name]
	if !ok {
		return input
	}
	if strings.HasPrefix(name, "/skill:") {
		return strings.TrimSpace(template + "\n" + line)
	}
	args := arguments(line)
	return placeholder.ReplaceAllStringFunc(template, func(token string) string {
		expr := strings.Trim(token[1:], "{}")
		key, fallback, _ := strings.Cut(expr, ":-")
		if key == "ARGUMENTS" || key == "@" {
			if len(args) == 0 {
				return fallback
			}
			return strings.Join(args, " ")
		}
		if strings.HasPrefix(key, "@:") {
			start, length, limited := strings.Cut(key[2:], ":")
			n, _ := strconv.Atoi(start)
			if n < 1 || n > len(args) {
				return ""
			}
			tail := args[n-1:]
			if limited {
				count, _ := strconv.Atoi(length)
				tail = tail[:min(count, len(tail))]
			}
			return strings.Join(tail, " ")
		}
		n, _ := strconv.Atoi(key)
		if n < 1 || n > len(args) || args[n-1] == "" {
			return fallback
		}
		return args[n-1]
	})
}
