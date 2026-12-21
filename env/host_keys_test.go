package env

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestVerifiedHostKeys(t *testing.T) {
	target := SSHTarget{HostKeyAlias: "test", KnownHostsFile: filepath.Join(t.TempDir(), "known_hosts")}
	a, _ := ephemeralKey(t)
	b, _ := ephemeralKey(t)
	first := "test " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(a.PublicKey())))
	other := "test " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(b.PublicKey())))
	ctx := t.Context()
	const prefix = "# keep this\r\ntesting invalid entry"
	if err := os.WriteFile(target.KnownHostsFile, []byte(prefix), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(expected string) {
		t.Helper()
		data, err := os.ReadFile(target.KnownHostsFile)
		if err != nil || string(data) != expected {
			t.Fatal(err, string(data))
		}
	}
	for _, bad := range []string{"", "test ssh-ed25519 invalid", "other " + first, first + "\n" + other, "@cert-authority " + first, strings.Replace(first, "ssh-ed25519", "ssh-rsa", 1)} {
		if err := target.AcceptHostKey(ctx, first, bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
		check(prefix)
	}
	if err := target.AcceptHostKey(ctx, first, other); !errors.Is(err, ErrHostKeyChanged) {
		t.Fatal(err)
	}
	check(prefix)
	if err := target.AcceptHostKey(ctx, first, first+" duplicate"); err != nil {
		t.Fatal(err)
	}
	check(prefix + "\n" + first + "\n")
	if err := target.ForgetHostKey(ctx); err != nil {
		t.Fatal(err)
	}
	check(prefix + "\n")
}

func TestConcurrentHostKeyChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "known_hosts")
	a, _ := ephemeralKey(t)
	key := string(ssh.MarshalAuthorizedKey(a.PublicKey()))
	ctx := t.Context()
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			target := SSHTarget{HostKeyAlias: fmt.Sprintf("host-%d", i), KnownHostsFile: path}
			if err := target.AcceptHostKey(ctx, target.HostKeyAlias+" "+key); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if strings.Count(string(data), fmt.Sprintf("host-%d %s", i, key)) != 1 {
			t.Fatal("missing or duplicate host key", i)
		}
	}
}
