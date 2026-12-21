package execution

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestPipeFixture(t *testing.T) {
	switch os.Getenv("PI_GO_PIPES") {
	case "echo":
		if os.Getenv("PI_GO_PARENT") != "" {
			os.Exit(87)
		}
		_, _ = os.Stderr.Write([]byte{0, 0xff, 13, 10})
		if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
			os.Exit(88)
		}
		os.Exit(19)
	case "block":
		time.Sleep(30 * time.Second)
		os.Exit(89)
	case "quick":
		os.Exit(0)
	}
}

func pipeFixture(t *testing.T, mode string) pienv.ProcessOptions {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	inherit := false
	return pienv.ProcessOptions{
		CWD: t.TempDir(), Argv: []string{exe, "-test.run=^TestPipeFixture$"},
		Env:        fixtureEnv(t, map[string]string{"PI_GO_PIPES": mode, "GORACE": "atexit_sleep_ms=0"}),
		InheritEnv: &inherit,
	}
}

func TestProcessBinary(t *testing.T) {
	t.Setenv("PI_GO_PARENT", "private")
	c := watchService(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var out, diag bytes.Buffer
	o := pipeFixture(t, "echo")
	o.OnStdout = func(b []byte) { out.Write(b) }
	o.OnStderr = func(b []byte) { diag.Write(b) }
	p, err := c.OpenProcess(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	input := bytes.Repeat([]byte{0xff, 0x80, 0, 13, 10}, 1<<20)
	if n, err := p.WriteInput(ctx, input); n != len(input) || err != nil {
		t.Fatal(n, err)
	}
	if err := p.CloseStdin(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		code, err := p.Wait(ctx)
		if err != nil || code != 19 || p.PID <= 0 {
			t.Fatal(code, p.PID, err)
		}
	}
	if !bytes.Equal(out.Bytes(), input) || !bytes.Equal(diag.Bytes(), []byte{0, 255, 13, 10}) {
		t.Fatal(out.Len(), diag.Bytes())
	}
	if err := p.CloseStdin(ctx); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	for _, op := range []string{"processWrite", "processCloseStdin"} {
		_, err := c.Call(ctx, op, object{"target": p.RequestID()}, nil, nil, nil)
		expectRemoteError(t, err, "EBADF")
	}
}

func TestProcessBlockedWriter(t *testing.T) {
	c := watchService(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p, err := c.OpenProcess(ctx, pipeFixture(t, "block"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.WriteInput(ctx, make([]byte, 2<<20)); err != nil {
		t.Fatal(err)
	}
	wait, stop := context.WithCancel(ctx)
	stop()
	if _, err := p.Wait(wait); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	other, err := c.OpenProcess(ctx, pipeFixture(t, "quick"))
	if err != nil {
		t.Fatal(err)
	}
	if code, err := other.Wait(ctx); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestProcessStartupFailure(t *testing.T) {
	c := watchService(t)
	ctx := t.Context()
	o := pienv.ProcessOptions{CWD: t.TempDir()}
	_, err := c.OpenProcess(ctx, o)
	expectRemoteError(t, err, "EINVAL")
	o.Argv = []string{filepath.Join(o.CWD, "missing")}
	_, err = c.OpenProcess(ctx, o)
	expectRemoteError(t, err, "spawn_error")
	c.Hello.Features = nil
	_, err = c.OpenProcess(ctx, o)
	expectRemoteError(t, err, "not_supported")
}

func checkRemoteProcess(t *testing.T, ctx context.Context, remote *pienv.Remote) {
	t.Helper()
	o := pipeFixture(t, "echo")
	var out bytes.Buffer
	o.OnStdout = func(data []byte) { out.Write(data) }
	p, err := remote.OpenProcess(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte{0xff, 0, 13, 10, 0x80}
	if _, err := p.WriteInput(ctx, data); err != nil {
		t.Fatal(err)
	}
	if err := p.CloseStdin(ctx); err != nil {
		t.Fatal(err)
	}
	if code, err := p.Wait(ctx); err != nil || code != 19 || !bytes.Equal(out.Bytes(), data) {
		t.Fatal(code, err, out.Bytes())
	}
}
