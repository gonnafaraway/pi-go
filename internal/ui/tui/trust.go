package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

func TrustPrompt(in *os.File, out, stderr io.Writer) func(string) bool {
	if !Interactive(in, out) {
		return nil
	}
	return func(dir string) bool {
		_, _ = fmt.Fprintf(
			stderr,
			"Trust %q for this run? Project settings and MCP servers can run commands. [y/N] ",
			dir,
		)
		answer, _ := bufio.NewReader(in).ReadString('\n')
		answer = strings.TrimSpace(answer)
		return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
	}
}
