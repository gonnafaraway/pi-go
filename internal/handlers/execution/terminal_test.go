package execution

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

// A deterministic interactive program for both ConPTY and Unix PTYs.
func TestTerminalProgram(t *testing.T) {
	if os.Getenv("PI_GO_TERMINAL_FIXTURE") != "1" {
		return
	}
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		os.Exit(20)
	}
	fmt.Println("program-ready")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		os.Exit(21)
	}
	fmt.Println("received=" + strings.TrimSpace(line))
	os.Exit(7)
}

func terminalFixture(t *testing.T) pienv.TerminalOptions {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return pienv.TerminalOptions{
		CWD: t.TempDir(), Argv: []string{bin, "-test.run=^TestTerminalProgram$"},
		Env: map[string]string{"PI_GO_TERMINAL_FIXTURE": "1"}, Cols: 80, Rows: 24,
	}
}

func TestInteractiveTerminal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	c := watchService(t)
	var out bytes.Buffer
	ready := make(chan struct{}, 1)
	o := terminalFixture(t)
	o.OnData = func(chunk []byte, offset int64) {
		if offset != int64(out.Len()) {
			t.Errorf("offset %d after %d", offset, out.Len())
		}
		out.Write(chunk)
		if strings.Contains(out.String(), "program-ready") {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}
	terminal, err := c.OpenTerminal(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	select {
	case <-ready:
	case <-terminal.Done():
		code, err := terminal.Wait(ctx)
		t.Fatal(code, err, out.String())
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if terminal.PID <= 0 {
		t.Fatal(terminal.PID)
	}
	front, err := terminal.Foreground(ctx)
	if err != nil || front.Kind != "program" && (runtime.GOOS != "windows" || front.Kind != "unknown") {
		t.Fatal(front, err)
	}
	if err = terminal.Resize(ctx, 0, 81); err == nil {
		t.Fatal("zero width accepted")
	}
	if err = terminal.Resize(ctx, 100, 35); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Call(ctx, "lstat", object{"path": o.CWD}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	input := []byte("value-123\r")
	if n, err := terminal.WriteInput(ctx, input); err != nil || n != len(input) {
		t.Fatal(n, err)
	}
	code, err := terminal.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if code != 7 || !strings.Contains(out.String(), "received=value-123") {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
	if err = terminal.Resize(ctx, 72, 36); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func checkRemoteTerminal(t *testing.T, ctx context.Context, remote *pienv.Remote) {
	t.Helper()
	var output bytes.Buffer
	o := terminalFixture(t)
	o.OnData = func(chunk []byte, _ int64) { output.Write(chunk) }
	term, err := remote.OpenTerminal(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = term.Close() }()
	if _, err := term.WriteInput(ctx, []byte("ssh-terminal\r")); err != nil {
		t.Fatal(err)
	}
	code, err := term.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if code != 7 || !strings.Contains(output.String(), "received=ssh-terminal") {
		t.Fatal(code, output.String())
	}
}

func TestTerminalCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c := watchService(t)
	o := terminalFixture(t)
	o.Rows = 4097
	if term, err := c.OpenTerminal(ctx, o); err == nil {
		_ = term.Close()
		t.Fatal("invalid size")
	}
	o.Rows = 40
	term, err := c.OpenTerminal(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	early, stop := context.WithCancel(ctx)
	stop()
	if _, err = term.Wait(early); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = term.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = term.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = c.Call(ctx, "lstat", object{"path": o.CWD}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}
