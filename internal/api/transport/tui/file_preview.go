package tui

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

// Only infer languages for tool calls that identify a file. Markdown fences
// without a language and untrusted shell output stay plain text.
func languageFromPath(path string) string {
	name := path[strings.LastIndexAny(path, "/\\")+1:]
	ext := strings.ToLower(name[strings.LastIndexByte(name, '.')+1:])
	switch ext {
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs", "cjs":
		return "javascript"
	case "py":
		return "python"
	case "rb":
		return "ruby"
	case "rs":
		return "rust"
	case "kt":
		return "kotlin"
	case "groovy", "gradle":
		return "groovy"
	case "c", "h":
		return "c"
	case "cpp", "cc", "cxx", "hpp":
		return "cpp"
	case "cs":
		return "csharp"
	case "sh", "bash", "zsh":
		return "bash"
	case "ps1":
		return "powershell"
	case "html", "htm":
		return "html"
	case "yaml", "yml":
		return "yaml"
	case "md", "markdown":
		return "markdown"
	case "clj":
		return "clojure"
	case "ex", "exs":
		return "elixir"
	case "erl":
		return "erlang"
	case "hs":
		return "haskell"
	case "ml":
		return "ocaml"
	case "proto":
		return "protobuf"
	case "tf", "hcl":
		return "hcl"
	case "go", "java", "swift", "dart", "nix", "php", "fish", "sql", "css",
		"scss", "sass", "less", "json", "toml", "xml", "dockerfile", "makefile", "cmake",
		"lua", "perl", "r", "scala", "vim", "graphql":
		return ext
	default:
		return ""
	}
}

type fileCall struct {
	Path          string
	FilePath      string `json:"file_path"`
	Content       string
	Offset, Limit any
}

func lineNumber(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case string:
		x, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return x, err == nil && !math.IsNaN(x) && !math.IsInf(x, 0)
	}
	return 0, false
}

func (a fileCall) lineRange() string {
	if a.Offset == nil && a.Limit == nil {
		return ""
	}
	start := 1.0
	if a.Offset != nil {
		var ok bool
		if start, ok = lineNumber(a.Offset); !ok {
			return ""
		}
	}
	text := ":" + strconv.FormatFloat(start, 'f', -1, 64)
	if a.Limit != nil {
		count, ok := lineNumber(a.Limit)
		if !ok {
			return ""
		}
		if end := start + count - 1; end != 0 {
			text += "-" + strconv.FormatFloat(end, 'f', -1, 64)
		}
	}
	return text
}

// Track only the immediately preceding assistant turn. Matching by call ID
// keeps file paths correct when results from parallel reads arrive out of order.
func (s *screen) rememberFiles(blocks []agent.Block) {
	clear(s.fileCalls)
	for _, b := range blocks {
		if b.Type != "toolCall" || b.ID == "" || (b.Name != "read" && b.Name != "write" && b.Name != "edit") {
			continue
		}
		if s.fileCalls == nil {
			s.fileCalls = make(map[string]agent.Block)
		}
		s.fileCalls[b.ID] = b
	}
}

func displayPath(path string) string {
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(safe(path))
}

func (s *screen) toolMessage(m agent.Message) {
	role, icon := "success", "✓ "
	if m.IsError {
		role, icon = "error", "× "
	}
	var args fileCall
	if call, ok := s.fileCalls[m.ToolCallID]; ok && call.Name == m.ToolName {
		delete(s.fileCalls, m.ToolCallID)
		if json.Unmarshal(call.Arguments, &args) != nil {
			args = fileCall{}
		}
	}
	if args.FilePath != "" {
		args.Path = args.FilePath
	}
	label := s.colors.style(role).Render(icon + safe(m.ToolName))
	if args.Path != "" {
		path := displayPath(args.Path)
		label += " " + s.colors.style("accent").Render(path)
		if m.ToolName == "read" {
			label += s.colors.style("warning").Render(args.lineRange())
		}
	}
	s.transcript.WriteString(label + "\n")
	if m.ToolName == "write" && args.Content != "" {
		s.transcript.WriteString(s.filePreview(args.Path, args.Content))
	}
	if !s.expanded && !m.IsError {
		return
	}
	if m.ToolName == "read" && !m.IsError {
		s.transcript.WriteString(s.filePreview(args.Path, session.Text(m)))
		return
	}
	s.transcript.WriteString(safe(session.Text(m)) + "\n")
}

func (s *screen) filePreview(path, content string) string {
	text := strings.TrimRight(safe(content), "\n")
	if text == "" {
		return ""
	}
	remaining := 0
	total := 1 + strings.Count(text, "\n")
	if !s.expanded && total > 10 {
		remaining = total - 10
		end := 0
		for range 10 {
			end += strings.IndexByte(text[end:], '\n') + 1
		}
		text = text[:end-1]
	}
	text = strings.ReplaceAll(text, "\t", "   ")
	if language := languageFromPath(path); language != "" {
		text = s.colors.highlight(text, language)
	} else {
		text = s.colors.style("toolOutput").Render(text)
	}
	text += "\n"
	if remaining > 0 {
		hint := ""
		if keys := s.keys["app.tools.expand"]; len(keys) > 0 {
			hint = ", " + safe(keys[0]) + " to expand"
		}
		line := fmt.Sprintf("... (%d more lines, %d total%s)", remaining, total, hint)
		text += s.colors.style("muted").Render(line) + "\n"
	}
	return text
}
