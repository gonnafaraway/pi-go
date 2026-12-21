package execution

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	openssh "github.com/gonnafaraway/pi-go/internal/integration/external/ssh"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

// This server accepts one ephemeral client key and one exact command shape.
// It runs Serve in-process and never passes the received text to a shell.
func serveLoopback(ctx context.Context, conn net.Conn, cfg *ssh.ServerConfig) error {
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	server, chans, requests, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = server.Close() }()
	go ssh.DiscardRequests(requests)
	incoming, ok := <-chans
	if !ok || incoming.ChannelType() != "session" {
		return errors.New("missing SSH session")
	}
	stream, events, err := incoming.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	for event := range events {
		if event.Type != "exec" {
			_ = event.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if err := ssh.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		match := regexp.MustCompile(`^pi-env serve --token ([[:xdigit:]]{32})$`).FindStringSubmatch(payload.Command)
		if len(match) != 2 {
			_ = event.Reply(false, nil)
			return errors.New("unexpected daemon command")
		}
		if err := event.Reply(true, nil); err != nil {
			return err
		}
		return Serve(ctx, stream, stream, match[1])
	}
	return errors.New("no daemon command")
}

func ephemeralKey(t *testing.T) (ssh.Signer, ed25519.PrivateKey) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer, key
}

func TestOpenSSHLoopback(t *testing.T) {
	exe, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("OpenSSH is unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	host, _ := ephemeralKey(t)
	client, key := ephemeralKey(t)
	wrongHost, _ := ephemeralKey(t)
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() != "fixture" || !bytes.Equal(key.Marshal(), client.PublicKey().Marshal()) {
				return nil, errors.New("unknown fixture key")
			}
			return nil, nil
		},
	}
	config.AddHostKey(host)
	dir := t.TempDir()
	target := openssh.SSHTarget{
		Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "fixture",
		HostKeyAlias: "test-host", KnownHostsFile: filepath.Join(dir, "known_hosts"),
		IdentityFile: filepath.Join(dir, "client"), IdentityAgent: "none",
		ConfigFile: filepath.Join(dir, "config"), Executable: exe,
	}
	block, err := ssh.MarshalPrivateKey(key, "pi-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.IdentityFile, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	// Windows ignores the POSIX mode on creation. Limit this one temporary
	// key to the test process owner before handing the path to OpenSSH.
	if runtime.GOOS == "windows" {
		current, err := user.Current()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(
			ctx,
			"icacls.exe",
			target.IdentityFile,
			"/inheritance:r",
			"/grant:r",
			"*"+current.Uid+":F",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("protect temporary key: %v: %s", err, out)
		}
	}
	if err := os.WriteFile(target.ConfigFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pin := func(key ssh.Signer) {
		t.Helper()
		line := append([]byte(target.HostKeyAlias+" "), ssh.MarshalAuthorizedKey(key.PublicKey())...)
		if err := target.AcceptHostKey(ctx, string(line)); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 3)
	go func() {
		for range 3 {
			conn, err := listener.Accept()
			if err != nil {
				done <- err
				return
			}
			done <- serveLoopback(ctx, conn, config)
		}
	}()
	pin(wrongHost)
	remote, err := pienv.StartRemote(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remote.Close() }()
	if _, err := remote.Connect(ctx); err == nil || !strings.Contains(strings.ToLower(err.Error()), "host key") {
		t.Fatal("expected pinned key rejection", err)
	}
	if err := target.AcceptHostKey(
		ctx,
		target.HostKeyAlias+" "+string(ssh.MarshalAuthorizedKey(host.PublicKey())),
	); !errors.Is(
		err,
		openssh.ErrHostKeyChanged,
	) {
		t.Fatal("accepted changed host key", err)
	}
	if err := target.ForgetHostKey(ctx); err != nil {
		t.Fatal(err)
	}
	pin(host)
	project := t.TempDir()
	tools, err := remote.Tools(ctx, project, "write", "read")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tools.Execute(ctx, "write", []byte(`{"path":"sample","content":"Привет"}`)); err != nil {
		t.Fatal(err)
	}
	watcher, err := remote.Watch(
		ctx,
		[]pienv.WatchTarget{{Path: project}},
		pienv.WatchOptions{Mode: "polling", PollInterval: 30 * time.Millisecond},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()
	disconnected, err := remote.OpenTerminal(ctx, terminalFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := remote.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "during-disconnect"), []byte("change"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := disconnected.Wait(ctx); err == nil || ctx.Err() != nil {
		t.Fatal("terminal survived lost connection", err)
	}
	value, err := tools.Execute(ctx, "read", []byte(`{"path":"sample"}`))
	if err != nil || value != "Привет" {
		t.Fatal(value, err)
	}
	if event := watchEvent(t, watcher); event.Kind != "overflow" {
		t.Fatal("missing reconnect notification", event)
	}
	if _, err := tools.Execute(ctx, "write", []byte(`{"path":"sample","content":"after recovery"}`)); err != nil {
		t.Fatal(err)
	}
	waitPath(t, watcher, filepath.Join(project, "sample"))
	watcher.Stop()
	checkRemoteTerminal(t, ctx, remote)
	checkRemoteProcess(t, ctx, remote)
	if err := remote.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		select {
		case err := <-done:
			if i == 0 && err == nil {
				t.Fatal("untrusted connection accepted")
			}
		case <-ctx.Done():
			t.Fatal(fmt.Errorf("loopback session %d: %w", i, ctx.Err()))
		}
	}
}
