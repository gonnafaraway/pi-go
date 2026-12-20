package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestFileLanguagesMatchPi(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to check Pi language mappings")
	}
	source, err := os.ReadFile(
		filepath.Join(root, "packages", "coding-agent", "src", "modes", "interactive", "theme", "theme.ts"),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(source), "const extToLang: Record<string, string> = {")
	if !ok {
		t.Fatal("language table not found")
	}
	table, _, _ = strings.Cut(table, "};")
	rows := regexp.MustCompile(`(\w+): "([^"]+)"`).FindAllStringSubmatch(table, -1)
	if len(rows) != 62 {
		t.Fatal("check source language count", len(rows))
	}
	for _, row := range rows {
		if got := languageFromPath("dir/source." + strings.ToUpper(row[1])); got != row[2] {
			t.Errorf("%s: got %q, want %q", row[1], got, row[2])
		}
		if grammars()[row[2]] == nil && row[2] != "go" {
			t.Errorf("missing grammar for %s", row[2])
		}
	}
}

func TestFilePreview(t *testing.T) {
	s := &screen{expanded: true, colors: palette{"syntaxKeyword": "#dd0000", "syntaxNumber": "#00dd00"}}
	s.rememberFiles([]agent.Block{
		{
			Type:      "toolCall",
			Name:      "read",
			ID:        "one",
			Arguments: json.RawMessage(`{"file_path":"a.go","offset":"3","limit":2}`),
		},
		{Type: "toolCall", Name: "read", ID: "two", Arguments: json.RawMessage(`{"path":"b.py","limit":"4"}`)},
	})
	s.toolMessage(
		agent.Message{Role: "toolResult", ToolCallID: "two", ToolName: "read", Content: agent.Text("return 12\n")},
	)
	s.toolMessage(
		agent.Message{
			Role:       "toolResult",
			ToolCallID: "one",
			ToolName:   "read",
			Content:    agent.Text("func f() {\n\treturn\n}\n"),
		},
	)
	plain := ansi.Strip(s.transcript.String())
	if plain != "✓ read b.py:1-4\nreturn 12\n✓ read a.go:3-4\nfunc f() {\n   return\n}\n" ||
		plain == s.transcript.String() || len(s.fileCalls) != 0 {
		t.Fatalf("%q", s.transcript.String())
	}
	if languageFromPath(`C:\path.with.dots\Dockerfile`) != "dockerfile" || languageFromPath("test.go/README") != "" {
		t.Fatal("incorrect basename")
	}
}

func TestWritePreviewAndErrors(t *testing.T) {
	s := &screen{keys: bindings{"app.tools.expand": {"ctrl+o"}}}
	body := strings.Repeat("x\n", 10) + "last\n\n"
	raw, _ := json.Marshal(map[string]string{"path": "out.go", "content": body})
	s.rememberFiles([]agent.Block{{Type: "toolCall", ID: "abc", Name: "write", Arguments: raw}})
	s.toolMessage(agent.Message{Role: "toolResult", ToolCallID: "abc", ToolName: "write", Content: agent.Text("saved")})
	got := ansi.Strip(s.transcript.String())
	if strings.Contains(got, "last") || strings.Contains(got, "saved") ||
		!strings.Contains(got, "1 more lines, 11 total, ctrl+o to expand") {
		t.Fatal(got)
	}
	s.transcript.Reset()
	s.expanded = true
	s.transcript.WriteString(s.filePreview("out.go", body))
	if ansi.Strip(s.transcript.String()) != strings.TrimSuffix(body, "\n") {
		t.Fatal(s.transcript.String())
	}
	s.transcript.Reset()
	s.rememberFiles(
		[]agent.Block{
			{
				Type:      "toolCall",
				ID:        "r",
				Name:      "read",
				Arguments: json.RawMessage(`{"path":"file\nname.go","limit":"NaN"}`),
			},
		},
	)
	s.toolMessage(
		agent.Message{
			Role:       "toolResult",
			ToolCallID: "r",
			ToolName:   "read",
			IsError:    true,
			Content:    agent.Text("error\x1b[31m"),
		},
	)
	if got := s.transcript.String(); strings.Contains(got, "\x1b[31m") ||
		!strings.Contains(ansi.Strip(got), "file name.go\nerror") {
		t.Fatal(got)
	}
}
