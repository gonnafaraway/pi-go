package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestExplicitSyntaxLanguages(t *testing.T) {
	p := palette{
		"syntaxKeyword":   "#dd0000",
		"syntaxNumber":    "#00dd00",
		"syntaxString":    "#dddd00",
		"syntaxComment":   "#aaaaaa",
		"syntaxType":      "#00dddd",
		"syntaxFunction":  "#ff00ff",
		"syntaxOperator":  "#0000ff",
		"toolDiffAdded":   "#112233",
		"toolDiffRemoved": "#335577",
	}
	for lang, src := range map[string]string{
		"Go":       "func сумма(x int) int {\n\treturn x + 7 // проверка\n}",
		"golang":   "var x = `много\nстрок`",
		"python":   "def add(x):\n    return x + 1",
		"js":       "const path = 'example';",
		"ts":       "const n: number = 42;",
		"json":     "{\"name\": \"demo\", \"n\": 10}",
		"bash":     "echo \"hello\"",
		"rust":     "fn main() { let x = 1; }",
		"diff":     "-x\n+y",
		"markdown": "# Новости\n\n- **title** and [link](https://example.com)",
		"less":     "@color: #123;\n.demo { color: @color; }",
	} {
		t.Run(lang, func(t *testing.T) {
			colored := p.highlight(src, lang)
			if ansi.Strip(colored) != src || colored == src {
				t.Fatalf("%s rejected or changed: %q", lang, colored)
			}
		})
	}
	t.Log("registered language labels", len(grammars()))
}

func TestHighlightFallsBackToPlainCode(t *testing.T) {
	p := palette{"mdCodeBlock": "#00ff00", "syntaxNumber": "#ff0000"}
	for language, code := range map[string]string{"": "4", "unknown-kind": "4", "go": strings.Repeat("x", 65537)} {
		if got := p.highlight(code, language); got != p.style("mdCodeBlock").Render(code) {
			t.Fatal(language)
		}
	}
	source := "```go\nfunc test() { return 42 }\n```"
	if got := ansi.Strip(p.markdown(source)); got != "```go\n  func test() { return 42 }\n```" {
		t.Fatal(got)
	}
}

func TestGoThemeRoles(t *testing.T) {
	p := palette{
		"syntaxKeyword":  "#ff0000",
		"syntaxFunction": "#0000ff",
		"syntaxComment":  "#00ffff",
		"syntaxNumber":   "#00ff00",
	}
	got := p.highlight("func test(){ return 42 } // ok", "go")
	for token, role := range map[string]string{"func": "syntaxKeyword", "test": "syntaxFunction", "42": "syntaxNumber", "// ok": "syntaxComment"} {
		if !strings.Contains(got, p.style(role).Render(token)) {
			t.Error(role, got)
		}
	}
}
