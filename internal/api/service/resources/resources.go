// Package resources loads explicit Markdown prompts and skills.
package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Library map[string]string

func Load(prompts, skills string) (Library, error) {
	lib := Library{}
	for _, dir := range filepath.SplitList(prompts) {
		files, err := filepath.Glob(filepath.Join(dir, "*.md"))
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(dir, ".md") {
			files = []string{dir}
		}
		for _, file := range files {
			text, err := body(file)
			if err != nil {
				return nil, err
			}
			lib["/"+strings.TrimSuffix(filepath.Base(file), ".md")] = text
		}
	}
	for _, dir := range filepath.SplitList(skills) {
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
			text, err := body(file)
			if err != nil {
				return nil, err
			}
			base, err := filepath.Abs(filepath.Dir(file))
			if err != nil {
				return nil, err
			}
			lib["/skill:"+filepath.Base(base)] = fmt.Sprintf("Skill directory: %s\n%s", base, text)
		}
	}
	return lib, nil
}

func body(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(s, "---\n"); ok {
		if _, after, found := strings.Cut(rest, "\n---\n"); found {
			s = after
		}
	}
	return strings.TrimSpace(s), nil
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
	re := regexp.MustCompile(`\$(ARGUMENTS|@|[0-9]+|\{(@|[0-9]+)(:-[^}]*|:[0-9]+(:[0-9]+)?)?\})`)
	return re.ReplaceAllStringFunc(template, func(token string) string {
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
