package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Only use an explicitly configured or installed package. The project being
// edited is not a trusted source of instructions about the agent itself.
func Documentation() string {
	dir := os.Getenv("PI_PACKAGE_DIR")
	if dir == "" {
		if exe, err := os.Executable(); err == nil {
			if target, err := filepath.EvalSymlinks(exe); err == nil {
				exe = target
			}
			dir = filepath.Dir(exe)
		}
	}
	return documentationFor(dir)
}

func documentationFor(dir string) string {
	const repo = "https://github.com/gonnafaraway/pi-go"
	readme, docs, examples := repo+"/blob/main/README.md", repo+"/tree/main/docs", repo+"/tree/main/examples"
	if root, err := filepath.Abs(dir); err == nil && dir != "" && !strings.ContainsAny(root, "\r\n<>") {
		if regularFile(root, "README.md") && regularFile(root, "docs/guide.md") &&
			regularFile(root, "examples/extensions/notes.ts") {
			readme = filepath.Join(root, "README.md")
			docs = filepath.Join(root, "docs")
			examples = filepath.Join(root, "examples")
		}
	}
	return fmt.Sprintf(
		`Pi documentation (read only when the user asks about the harness itself, its SDK, extensions, themes, skills, or TUI):
- Main documentation: %s
- Additional docs: %s
- Examples: %s
- Resolve documentation and example paths under these locations, independently of the current working directory.
- Read docs/guide.md for extensions, themes, skills, prompt templates, keybindings, TUI, the Go SDK, providers, models, packages, environment variables, MCP servers and codemode scripts.
- For extension commands and session storage see examples/extensions/notes.ts. Check docs/port.md for compatibility with upstream Pi.
- Before changing the harness, read the relevant documentation and examples in full and follow related references.`,
		readme,
		docs,
		examples,
	)
}

func regularFile(dir, name string) bool {
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && info.Mode().IsRegular()
}
