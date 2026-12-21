package roam

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func privateDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func upstreamClient(t *testing.T) Client {
	t.Helper()
	client := Client{Dir: privateDataDir(t)}
	if _, err := os.Stat(
		filepath.Join(os.Getenv("PI_TEST_PI_SOURCE"), "apps", "roam", "src", "local-socket.ts"),
	); errors.Is(
		err,
		os.ErrNotExist,
	) {
		client.Protocol = LegacyP4
	}
	return client
}

func channelTest(t *testing.T, dir, mode string) *exec.Cmd {
	t.Helper()
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	script := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "roam-channel.mjs")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return exec.CommandContext(ctx, "node", "--no-warnings", "--experimental-strip-types", script, root, dir, mode)
}

func TestGoClientWithPiRoam(t *testing.T) {
	c := upstreamClient(t)
	cmd := channelTest(t, c.Dir, "server")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err, stderr.String())
		}
	}()
	scan := bufio.NewScanner(out)
	if !scan.Scan() || scan.Text() != "ready" {
		t.Fatal("server unavailable", scan.Err())
	}
	ctx := t.Context()
	start, err := c.Status(ctx)
	if err != nil || start.Kind != "starting" || start.Step != "loading the plugins" {
		t.Fatal(start, err)
	}
	status, err := c.Status(ctx)
	want := Status{
		Kind:      "running",
		PID:       123,
		Workers:   []int{234},
		Port:      4321,
		Version:   "fixture",
		StartedAt: 1700000000000,
		Applying: &ApplyStatus{
			On:    "reload",
			Since: 1700000000412,
		},
		FailedStarts: []FailedStart{{At: 123, Exit: "test"}},
		Failing:      []string{"demo"},
	}
	if err != nil || !reflect.DeepEqual(status, want) {
		t.Fatal(status, err)
	}
	checkCommands(t, c)
	if link, err := c.OwnerLink(ctx); err != nil || !strings.HasSuffix(link, "/#fixture") {
		t.Fatal("owner link failed", err)
	}
}

func checkCommands(t *testing.T, c Client) {
	t.Helper()
	ctx := t.Context()
	const args = `{"label":"мир"}`
	value, err := c.Command(ctx, "echo", json.RawMessage(args))
	if err != nil || string(value) != args {
		t.Fatal(string(value), err)
	}
	value, err = c.Command(ctx, "echo", json.RawMessage("null"))
	if err != nil || string(value) != "null" {
		t.Fatal(string(value), err)
	}
	if _, err := c.Command(
		ctx,
		"fail",
		nil,
	); !errors.Is(err, ErrCommandFailed) ||
		strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	if _, err := c.Command(ctx, "unknown", nil); !errors.Is(err, ErrUnknownCommand) {
		t.Fatal(err)
	}
}

func runChannel(t *testing.T, c Client) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	server := Server{
		Protocol: c.Protocol,
		Status: func(context.Context) Status {
			return Status{Kind: "running", Version: "test", StartedAt: 123, Port: 4321}
		},
		Commands: map[string]Command{
			"echo": func(_ context.Context, args json.RawMessage) (json.RawMessage, error) { return args, nil },
			"fail": func(context.Context, json.RawMessage) (json.RawMessage, error) {
				return nil, errors.New("private failure")
			},
			"panic": func(context.Context, json.RawMessage) (json.RawMessage, error) { panic("private panic") },
		},
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, c.Dir) }()
	stop := func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}
	deadline, finish := context.WithTimeout(ctx, 6*time.Second)
	defer finish()
	for {
		if _, err := c.Origin(deadline); err == nil {
			return stop
		}
		select {
		case err := <-done:
			cancel()
			t.Fatal(err)
		case <-deadline.Done():
			stop()
			t.Fatal("channel unavailable")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestLocalChannel(t *testing.T) {
	c := Client{Dir: privateDataDir(t)}
	for range 2 {
		func() {
			stop := runChannel(t, c)
			defer stop()
			if ln, err := c.Protocol.listenLocal(t.Context(), c.Dir); err == nil {
				_ = ln.Close()
				ln.release()
				t.Fatal("another listener replaced the owner")
			}
			if _, err := c.Command(t.Context(), "panic", nil); !errors.Is(err, ErrCommandFailed) {
				t.Fatal(err)
			}
			checkCommands(t, c)
		}()
	}
}

func TestPiRoamClientWithGo(t *testing.T) {
	c := upstreamClient(t)
	cmd := channelTest(t, c.Dir, "client")
	stop := runChannel(t, c)
	defer stop()
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var replies []struct {
		Kind   string `json:"kind"`
		Answer reply  `json:"answer"`
	}
	if err := json.Unmarshal(raw, &replies); err != nil || len(replies) != 4 {
		t.Fatal(err, string(raw))
	}
	for i, kind := range []string{"running", "answer", "unknown", "failed"} {
		if replies[i].Kind != "answered" || replies[i].Answer.Kind != kind {
			t.Fatal(string(raw))
		}
	}
	if replies[0].Answer.Port != 4321 || string(replies[1].Answer.Value) != `{"label":"мир"}` ||
		bytes.Contains(raw, []byte("private")) {
		t.Fatal(string(raw))
	}
}
