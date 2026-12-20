package tui

import (
	_ "embed"
	"path/filepath"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

//go:embed changelog.md
var changelog string

// Keep argument hints and completions in the same order.
func commandUsage() []string {
	return []string{
		"help",
		"share [gist|radius]",
		"login [provider]",
		"logout [provider]",
		"mcp [login|logout|reconnect] [server]",
		"settings",
		"scoped-models",
		"model [provider/model]",
		"thinking [level]",
		"session",
		"resume [file]",
		"new",
		"fork [entry]",
		"clone",
		"tree [entry]",
		"name [title]",
		"label <entry> [text]",
		"copy",
		"export [file.html|file.jsonl]",
		"import <file.jsonl>",
		"retry",
		"compact [instructions]",
		"history",
		"theme [name]",
		"trust [allow|deny|parent|clear]",
		"reload",
		"hotkeys",
		"bug [--session] [description]",
		"changelog",
		"quit",
		"exit",
	}
}

func builtinNames() []string {
	names := commandUsage()
	for i, usage := range names {
		names[i], _, _ = strings.Cut(usage, " ")
	}
	return names
}

func commandHelp() string {
	var out strings.Builder
	for i, usage := range commandUsage() {
		if i > 0 {
			if i%3 == 0 {
				out.WriteByte('\n')
			} else {
				out.WriteString("   ")
			}
		}
		out.WriteByte('/')
		out.WriteString(usage)
	}
	out.WriteString("\nType @ to find files or / for commands. Use arrows, Tab to insert, Esc to dismiss.\n")
	out.WriteString("Enter during a turn steers. Alt+Enter queues a follow-up. Esc cancels. PgUp/PgDown scroll.\n")
	out.WriteString("!command runs in the enabled shell. !!command keeps output out of model context.")
	return out.String()
}

func (s *screen) reportBug(arg string) error {
	flag, hint, _ := strings.Cut(arg, " ")
	include := flag == "--session"
	if !include {
		hint = arg
	}
	path, err := s.log.ExportBugReport(filepath.Join(s.options.AgentDir, "bug-reports"), session.BugReport{
		Hint:           hint,
		IncludeSession: include,
		Provider:       s.options.Provider,
		Model:          s.options.Model,
		Thinking:       s.options.Thinking,
	})
	if err != nil {
		return err
	}
	message := "Transcript excluded."
	if include {
		message = "Includes the raw branch, file contents and command output."
	}
	s.note("Local bug report saved to " + path + "\n" + message + " Review before sharing. Nothing was uploaded.")
	return nil
}
