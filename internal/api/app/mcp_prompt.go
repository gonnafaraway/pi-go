package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/muesli/cancelreader"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

func mcpLoginPrompt(name string, in *os.File, out io.Writer, noBrowser bool) mcp.LoginPrompt {
	terminal := in != nil && term.IsTerminal(in.Fd())
	show := func(link string) error {
		if _, err := fmt.Fprintf(out, "Open this URL in your browser to sign in to %q:\n%s\n", name, link); err != nil {
			return err
		}
		if terminal && !noBrowser {
			// The printed URL remains usable if the desktop has no browser.
			_ = oauth.OpenMCPBrowser(link)
		}
		return nil
	}
	prompt := mcp.LoginPrompt{Show: show}
	if terminal && (runtime.GOOS != "windows" || in.Fd() == os.Stdin.Fd()) {
		prompt.ReadRedirect = func(ctx context.Context) (string, error) {
			return promptRedirect(ctx, in, out)
		}
	}
	return prompt
}

// The browser and the terminal can finish sign-in concurrently. Stop reading
// before returning control to the editor so a paste cannot become a message.
func promptRedirect(ctx context.Context, in *os.File, out io.Writer) (string, error) {
	state, err := term.MakeRaw(in.Fd())
	if err != nil {
		return "", nil // The loopback listener remains available.
	}
	defer func() { _ = term.Restore(in.Fd(), state) }()
	reader, err := cancelreader.NewReader(in)
	if err != nil {
		return "", nil
	}
	defer func() { _ = reader.Close() }()
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		reader.Cancel()
		close(done)
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	_, _ = fmt.Fprint(
		out,
		"If your browser is on another machine, paste the redirect URL here (hidden) and press Enter. ",
	)
	defer func() { _, _ = fmt.Fprint(out, "\r\n") }()
	return hiddenRedirect(reader)
}

func hiddenRedirect(input io.Reader) (string, error) {
	reader := bufio.NewReader(input)
	var line []byte
	defer func() { clear(line) }()
	for len(line) <= 16<<10 {
		b, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		switch b {
		case 3, 4:
			return "", context.Canceled
		case '\r', '\n':
			text := strings.TrimSpace(string(line))
			return strings.TrimSuffix(strings.TrimPrefix(text, "\x1b[200~"), "\x1b[201~"), nil
		case 8, 127:
			if n := len(line); n > 0 {
				line[n-1] = 0
				line = line[:n-1]
			}
		default:
			line = append(line, b)
		}
	}
	return "", errors.New("MCP redirect URL is too long")
}
