package execution

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestTerminalReplay(t *testing.T) {
	var r replayBuffer
	var total []byte
	for _, size := range []int{31, replayCapacity + 7, 4096, replayCapacity - 1, 15} {
		data := make([]byte, size)
		_, _ = rand.Read(data)
		r.append(data)
		total = append(total, data...)
		oldest := max(0, len(total)-replayCapacity)
		for _, from := range []int{0, oldest + 1, len(total) - 1, len(total) + 100} {
			buf := make([]byte, replayCapacity)
			got, n := r.read(buf, int64(from))
			want := min(len(total), max(from, oldest))
			if got != int64(want) || !bytes.Equal(buf[:n], total[want:]) {
				t.Fatalf(
					"read at %d after %d bytes: got offset %d length %d, want offset %d",
					from,
					len(total),
					got,
					n,
					want,
				)
			}
		}
	}
}

func expectRemoteError(t *testing.T, err error, want string) {
	t.Helper()
	var remote *pienv.Error
	if !errors.As(err, &remote) || remote.Code != want {
		t.Fatalf("expected %s, got %v", want, err)
	}
}

func TestOldDaemonRejectsKept(t *testing.T) {
	c := watchService(t)
	ctx := t.Context()
	_, err := c.OpenTerminal(ctx, pienv.TerminalOptions{Keep: &pienv.TerminalKeep{Scope: "test"}})
	expectRemoteError(t, err, "not_supported")
	_, err = c.ListTerminals(ctx, "")
	expectRemoteError(t, err, "not_supported")
	_, err = c.AttachTerminal(ctx, pienv.AttachTerminalOptions{})
	expectRemoteError(t, err, "not_supported")
	expectRemoteError(t, c.CloseTerminal(ctx, "", ""), "not_supported")
}

// Remove only the runtime entries of this randomly scoped test program.
func checkHolderRecovery(
	t *testing.T,
	ctx context.Context,
	scope string,
	term *pienv.Terminal,
	other *pienv.Connection,
) {
	t.Helper()
	folder, err := scopeFolder(scope, false)
	if err != nil {
		t.Fatal(err)
	}
	p := holderPath{folder, term.Kept}
	p.remove()
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatal("terminal did not restore its runtime directory")
		}
		time.Sleep(50 * time.Millisecond)
		raw, err := os.ReadFile(p.metadata())
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var meta struct {
			PID   int
			Scope string
		}
		if err != nil || json.Unmarshal(raw, &meta) != nil || meta.Scope != scope || meta.PID != term.PID {
			t.Fatalf("unexpected restored metadata %q, err %v", raw, err)
		}
		break
	}
	list, err := other.ListTerminals(ctx, scope)
	if err != nil || len(list) != 1 || list[0].PID != term.PID {
		t.Fatal(list, err)
	}
	if _, err := term.Foreground(ctx); err != nil {
		t.Fatalf("lost existing attachment during repair: %v", err)
	}
}

func TestKeptTerminal(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no local peer check")
	}
	t.Setenv("PI_TEST_KEEP", "yes")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := func() *pienv.Connection {
		c, err := pienv.Start(ctx, exe)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	scope := rand.Text()
	first := start()
	second := start()
	o := terminalFixture(t)
	o.Keep = &pienv.TerminalKeep{Scope: scope, Tag: json.RawMessage(`{"name":"原稿"}`)}
	term, err := first.OpenTerminal(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = second.CloseTerminal(cleanup, scope, term.Kept)
	}()
	if !validTerminalID(term.Kept) {
		t.Fatal(term.Kept)
	}
	checkHolderRecovery(t, ctx, scope, term, second)
	term.Detach()
	if _, err := term.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	_ = first.Close()
	_, err = second.AttachTerminal(ctx, pienv.AttachTerminalOptions{Scope: scope + "x", ID: term.Kept})
	expectRemoteError(t, err, "ENOENT")
	_, err = second.AttachTerminal(ctx, pienv.AttachTerminalOptions{Scope: scope, ID: "../../not-an-id"})
	expectRemoteError(t, err, "ENOENT")
	list, err := second.ListTerminals(ctx, scope)
	if err != nil || len(list) != 1 || list[0].PID != term.PID || list[0].ExitCode != nil ||
		!bytes.Equal(list[0].Tag, o.Keep.Tag) {
		t.Fatal(list, err)
	}
	var output bytes.Buffer
	attached, err := second.AttachTerminal(
		ctx,
		pienv.AttachTerminalOptions{Scope: scope, ID: term.Kept, OnData: func(b []byte, at int64) {
			if int64(output.Len()) != at {
				t.Errorf("offset %d after %d bytes", at, output.Len())
			}
			output.Write(b)
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if attached.Attached == nil || attached.Attached.Cols != 80 || attached.Kept != term.Kept {
		t.Fatal(attached.Attached)
	}
	if err := attached.Resize(ctx, 105, 31); err != nil {
		t.Fatal(err)
	}
	if _, err := attached.Foreground(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := attached.WriteInput(ctx, []byte("resume\r")); err != nil {
		t.Fatal(err)
	}
	code, err := attached.Wait(ctx)
	if err != nil || code != 7 || !strings.Contains(output.String(), "received=resume") {
		t.Fatal(code, err, output.String())
	}
	tail := int64(output.Len() - 4)
	var last bytes.Buffer
	late, err := second.AttachTerminal(
		ctx,
		pienv.AttachTerminalOptions{
			Scope:  scope,
			ID:     term.Kept,
			From:   tail,
			OnData: func(b []byte, _ int64) { last.Write(b) },
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	code, err = late.Wait(ctx)
	if err != nil || code != 7 || late.Attached.From != tail || late.Attached.Cols != 105 ||
		last.String() != output.String()[tail:] {
		t.Fatal(code, err, late.Attached, last.String())
	}
	if err := late.Close(); err != nil {
		t.Fatal(err)
	}
	list, err = second.ListTerminals(ctx, scope)
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	running, err := second.OpenTerminal(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := running.Close(); err != nil {
		t.Fatal(err)
	}
	code, err = running.Wait(ctx)
	if err != nil || code != 137 && code != 1 {
		t.Fatal(code, err)
	}
}
