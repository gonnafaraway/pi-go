package env

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The helper substitutes for ssh and starts a real protocol server over pipes.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Getenv("PI_TEST_KEEP") == "yes" {
		var err error
		switch os.Args[1] {
		case "serve":
			err = ServeDaemon(context.Background(), os.Stdin, os.Stdout, os.Args[3])
		case "hold":
			err = HoldTerminal(os.Args[2], os.Args[3], os.Stdin, os.Stdout)
		default:
			os.Exit(m.Run())
		}
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) == 4 && os.Args[1] == "serve" && os.Args[2] == "--token" &&
		os.Getenv("PI_DEPLOY_TEST_SERVER") != "" {
		if Serve(context.Background(), os.Stdin, os.Stdout, os.Args[3]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 5 && os.Args[1] == "-T" && os.Getenv("PI_TEST_SSH_CHILD") == "yes" {
		if shell := os.Getenv("PI_TEST_DEPLOY_SHELL"); shell != "" {
			runDeploymentChild(shell)
			os.Exit(0)
		}
		end := len(os.Args) - 1
		if !slices.Equal(os.Args[end-5:end], []string{"--", "fixture", "pi-env", "serve", "--token"}) {
			_, _ = fmt.Fprintln(os.Stderr, "invalid SSH arguments")
			os.Exit(2)
		}
		if os.Getenv("PI_TEST_SSH_FAIL") == "yes" {
			_, _ = fmt.Fprintln(os.Stderr, "Host key verification failed.", os.Args[end])
			os.Exit(1)
		}
		if err := Serve(context.Background(), os.Stdin, os.Stdout, os.Args[end]); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func sshFixture(t *testing.T) SSHTarget {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return SSHTarget{
		Host:           "fixture",
		HostKeyAlias:   "test-host",
		KnownHostsFile: filepath.Join(t.TempDir(), "trusted hosts"),
		Executable:     exe,
	}
}

func TestSSHLoginShell(t *testing.T) {
	target := sshFixture(t)
	target.Daemon = "/usr/local/bin/pi-env"
	target.LoginShell = true
	args, err := target.arguments()
	if err != nil {
		t.Fatal(err)
	}
	const want = `exec "$SHELL" -lc 'exec "$0" "$@"' '/usr/local/bin/pi-env'`
	if args[len(args)-1] != want {
		t.Fatal(args)
	}
	target.Daemon = "bad'path"
	if _, err := target.arguments(); err == nil {
		t.Fatal("unsafe login command")
	}
}

func TestSSHArguments(t *testing.T) {
	target := sshFixture(t)
	target.User = "developer"
	target.Port = 2222
	target.IdentityFile = "keys/100% public"
	target.IdentityAgent = "agent"
	args, err := target.arguments()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"StrictHostKeyChecking=yes", "GlobalKnownHostsFile=none", "ForwardAgent=no", "HostKeyAlias=test-host",
		"ControlPath=none", "PreferredAuthentications=publickey", `IdentityFile="keys/100%% public"`, "BatchMode=yes", "-T", "PermitLocalCommand=no",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !slices.Equal(args[len(args)-7:], []string{"-l", "developer", "-p", "2222", "--", "fixture", "pi-env"}) {
		t.Fatal(args)
	}
	for _, change := range []func(*SSHTarget){
		func(s *SSHTarget) { s.Host = "-Fconfig" },
		func(s *SSHTarget) { s.Host = "something;echo" },
		func(s *SSHTarget) { s.User = "user name" },
		func(s *SSHTarget) { s.HostKeyAlias = "*" },
		func(s *SSHTarget) { s.KnownHostsFile = "" }, func(s *SSHTarget) { s.ControlPath = "\nProxyCommand" },
		func(s *SSHTarget) { s.Port = 65536 }, func(s *SSHTarget) { s.Daemon = "pi-env && echo" },
	} {
		bad := target
		change(&bad)
		if _, err := bad.arguments(); err == nil {
			t.Error("accepted invalid SSH argument")
		}
	}
}

func TestOpenSSHConfig(t *testing.T) {
	exe, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("OpenSSH is unavailable")
	}
	target := sshFixture(t)
	target.ConfigFile = filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(target.ConfigFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	args, err := target.arguments()
	if err != nil {
		t.Fatal(err)
	}
	// -G only prints the effective configuration. It never dials the host.
	data, err := exec.CommandContext(t.Context(), exe, append([]string{"-G"}, args...)...).CombinedOutput()
	if err != nil || !strings.Contains(string(data), "hostkeyalias test-host") ||
		!strings.Contains(string(data), "trusted hosts") {
		t.Fatalf("ssh -G: %v\n%s", err, data)
	}
}

func TestSSHRecovery(t *testing.T) {
	t.Setenv("PI_TEST_SSH_CHILD", "yes")
	t.Setenv("PI_TEST_SSH_FAIL", "yes")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	r, err := NewSSH(ctx, sshFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if _, err = r.Connect(
		ctx,
	); err == nil ||
		!strings.Contains(err.Error(), "Host key verification failed. [redacted]") {
		t.Fatal("missing startup diagnostic", err)
	}
	t.Setenv("PI_TEST_SSH_FAIL", "no")
	tools, err := r.Tools(ctx, t.TempDir(), "write", "read")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tools.Execute(ctx, "write", []byte(`{"path":"sample","content":"one"}`)); err != nil {
		t.Fatal(err)
	}
	first := tools.connection
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			data, err := tools.Execute(ctx, "read", []byte(`{"path":"sample"}`))
			if err != nil || data != "one" {
				t.Error(data, err)
			}
		})
	}
	wg.Wait()
	second, err := r.Connect(ctx)
	if err != nil || second == first {
		t.Fatal("no new connection", err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Connect(ctx); !errors.Is(err, context.Canceled) {
		t.Error("closed session was restarted", err)
	}
}

func TestSharedDialCancellation(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	unblock := make(chan struct{})
	r := newRemote(t.Context(), func(ctx context.Context) (*Connection, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-unblock:
			return nil, io.EOF
		}
	})
	defer func() { _ = r.Close() }()
	done := make(chan error, 1)
	go func() { _, err := r.Connect(t.Context()); done <- err }()
	<-started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Connect(ctx); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	close(unblock)
	if err := <-done; !errors.Is(err, io.EOF) || calls.Load() != 1 {
		t.Error("wrong shared result", err)
	}
}
