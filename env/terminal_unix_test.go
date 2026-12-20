//go:build !windows

package env

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestTerminalSizeAndExitDrain(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var out bytes.Buffer
	c := watchService(t)
	// A background job keeps the slave open after the foreground exits.
	term, err := c.OpenTerminal(ctx, TerminalOptions{
		CWD: t.TempDir(), Cols: 85, Rows: 26,
		Argv:   []string{"/bin/sh", "-c", `stty size; (trap '' HUP; sleep 3) & sleep .1; printf last; exit 13`},
		OnData: func(b []byte, _ int64) { out.Write(b) },
	})
	if err != nil {
		t.Fatal(err)
	}
	code, err := term.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if code != 13 || !strings.Contains(out.String(), "26 85") || !strings.HasSuffix(out.String(), "last") {
		t.Fatal(code, out.String())
	}
}
