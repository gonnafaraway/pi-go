//go:build !windows

package roam

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLongLocalSocket(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses Linux XDG_RUNTIME_DIR and /proc/self/fd")
	}
	for _, size := range []int{108, 109, 170} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			base := t.TempDir()
			if err := os.Chmod(base, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("XDG_RUNTIME_DIR", base)
			prefix := filepath.Join(base, "чат")
			n := size - len(filepath.Join(prefix, "server.sock"))
			if n < 1 {
				t.Skip("temporary folder is too long")
			}
			dir := prefix + strings.Repeat("x", n)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			// The server binds by a different, short name for the same directory.
			alias := filepath.Join(base, "bind")
			if err := os.Symlink(dir, alias); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("unix", filepath.Join(alias, "server.sock"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ln.Close() }()
			go func() {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				defer func() { _ = c.Close() }()
				if _, err := bufio.NewReader(c).ReadString('\n'); err == nil {
					_, _ = fmt.Fprintln(c, `{"kind":"running","port":3141}`)
				}
			}()
			got, err := (Client{Dir: dir}).Origin(t.Context())
			if err != nil || got != "http://127.0.0.1:3141" {
				t.Fatal(got, err)
			}
			if size > 108 {
				sum := sha256.Sum256([]byte(dir))
				target, err := os.Readlink(filepath.Join(base, "pi", fmt.Sprintf("%x", sum[:8])))
				if err != nil || target != dir {
					t.Fatal(target, err)
				}
			}
		})
	}
}

func TestShortLinkSafety(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0o700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if _, err := shortSocket(base, target, 1); err == nil {
		t.Fatal("accepted overlong alias")
	}
	path, err := shortSocket(base, target, 4096)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Dir(path)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/wrong", link); err != nil {
		t.Fatal(err)
	}
	if _, err = shortSocket(base, target, 4096); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatal(got, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(link, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = shortSocket(base, target, 4096); err == nil {
		t.Fatal("replaced regular file")
	}
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err = shortSocket(base, "/untrusted", 4096); err == nil {
		t.Fatal("accepted shared directory")
	}
}
