package roam

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
)

// Generated with the original local-pipe.ts implementation from b26feb7.
func TestPiPipeFixture(t *testing.T) {
	if got := LegacyP4.pipeName(`C:\Users\Тест\Pi\pis\default`); got != `\\.\pipe\p4-8aef66718c7436be2372b09ce146844a` {
		t.Fatal(got)
	}
	if got := LegacyP4.proof(
		[]byte(strings.Repeat("ef", 32)),
		strings.Repeat("ab", 16),
	); got != "f15a43aac93e97db19d8dfc5bb80f7029bc2830db8600e1aaeb53075f5b4711c" {
		t.Fatal("incompatible proof")
	}
}

func TestRoamChannelFixture(t *testing.T) {
	// Pi.Core.Tests/LocalPiChannelTests.cs at e96b9ca9.
	for _, dir := range []string{`C:\Users\Ann\AppData\Local\Pi\pis\default`, `c:\users\ann\appdata\local\pi\pis\DEFAULT`} {
		if name := PiRoam.pipeName(dir); name != `\\.\pipe\pi-roam-8fdd03cec1a75aba3896a42cbe2085e2` {
			t.Fatal(name)
		}
	}
	got := PiRoam.proof([]byte(strings.Repeat("a", 64)), "00112233445566778899aabbccddeeff")
	if got != "94463ca6f8b6f20b1276af294b43b048027b198b48917df0b3b34785e7febc52" {
		t.Fatal("wrong Pi Roam channel proof")
	}
}

func TestPiPipeOwnerLink(t *testing.T) {
	dir := t.TempDir()
	key := []byte(strings.Repeat("ab", 32))
	if err := os.WriteFile(filepath.Join(dir, "server.key"), key, 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := winio.ListenPipe(PiRoam.pipeName(dir), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const link = "http://127.0.0.1:4321/_p4/sign-in/owner/#example"
	done := make(chan error, 1)
	go func() {
		for i := range 3 {
			conn, err := ln.Accept()
			if err != nil {
				done <- err
				return
			}
			err = answerPipe(conn, i, key, link)
			_ = conn.Close()
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	got, err := (Client{Dir: dir}).OwnerLink(ctx)
	if err != nil || got != link {
		t.Fatal("owner link unavailable", err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func answerPipe(c net.Conn, i int, key []byte, link string) error {
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	r := bufio.NewScanner(c)
	if !r.Scan() || len(r.Text()) != 32 {
		return fmt.Errorf("missing nonce")
	}
	if i == 0 {
		_, _ = fmt.Fprintln(c, "unproven")
		if r.Scan() {
			return fmt.Errorf("request sent before successful proof")
		}
		return nil
	}
	if _, err := fmt.Fprintln(c, PiRoam.proof(key, r.Text())); err != nil {
		return err
	}
	if !r.Scan() {
		return io.ErrUnexpectedEOF
	}
	switch {
	case i == 1 && r.Text() == `{"kind":"status"}`:
		_, err := fmt.Fprintln(c, `{"kind":"running","port":4321}`)
		return err
	case i == 2 && r.Text() == `{"kind":"command","name":"owner-link"}`:
		_, err := fmt.Fprintf(c, "{\"kind\":\"answer\",\"value\":%q}\n", link)
		return err
	default:
		return fmt.Errorf("unexpected request")
	}
}
