package console

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/handlers/execution"
	remote "github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestHiddenRedirectInput(t *testing.T) {
	for _, raw := range []string{"abc\r", "abd\bc\n", "\x1b[200~abc\x1b[201~\r"} {
		s, err := hiddenRedirect(strings.NewReader(raw))
		if err != nil || s != "abc" {
			t.Fatal(err)
		}
	}
	if _, err := hiddenRedirect(strings.NewReader("\x03")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := hiddenRedirect(strings.NewReader(strings.Repeat("x", 17000))); err == nil {
		t.Fatal("unbounded input")
	}
}

func TestMCPRedirectChild(t *testing.T) {
	mode := os.Getenv("PI_MCP_PROMPT_TEST")
	if mode == "" {
		return
	}
	p := MCPLoginPrompt("fixture", os.Stdin, os.Stdout, true)
	if p.ReadRedirect == nil {
		os.Exit(3)
	}
	if mode == "cancel" {
		ctx, cancel := context.WithTimeout(t.Context(), 450*time.Millisecond)
		_, _ = p.ReadRedirect(ctx)
		cancel()
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			os.Exit(4)
		}
	}
	s, err := p.ReadRedirect(t.Context())
	if err != nil || s != "https://fixture.invalid/?code=private-test" {
		os.Exit(5)
	}
	os.Exit(0)
}

func TestMCPRedirectTerminal(t *testing.T) {
	for _, mode := range []string{"paste", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			server, client := net.Pipe()
			go func() { _ = execution.Serve(ctx, server, server, "fixture"); _ = server.Close() }()
			c, err := remote.Connect(ctx, client, "fixture")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ready := make(chan struct{}, 1)
			var out bytes.Buffer
			count := 1
			if mode == "cancel" {
				count = 2
			}
			term, err := c.OpenTerminal(ctx, remote.TerminalOptions{
				CWD: t.TempDir(), Argv: []string{exe, "-test.run=^TestMCPRedirectChild$"},
				Env:  map[string]string{"PI_MCP_PROMPT_TEST": mode, "GORACE": "atexit_sleep_ms=0"},
				Cols: 200, Rows: 25, OnData: func(b []byte, _ int64) {
					out.Write(b)
					if strings.Count(out.String(), "press Enter") >= count {
						select {
						case ready <- struct{}{}:
						default:
						}
					}
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = term.Close() }()
			select {
			case <-ctx.Done():
				t.Fatal("prompt was not ready")
			case <-ready:
			}
			if _, err := term.WriteInput(ctx, []byte("https://fixture.invalid/?code=private-test\r")); err != nil {
				t.Fatal(err)
			}
			code, err := term.Wait(ctx)
			if err != nil || code != 0 || strings.Contains(out.String(), "private-test") {
				t.Fatal("redirect input failed or was echoed", code, err)
			}
		})
	}
}
