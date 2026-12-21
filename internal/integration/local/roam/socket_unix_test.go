//go:build !windows

package roam

import (
	"bufio"
	"fmt"
	"net"
	"path/filepath"
	"testing"
)

func TestUnixOrigin(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("unix", filepath.Join(dir, "server.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		line, err := bufio.NewReader(conn).ReadString('\n')
		if err == nil && line == "{\"kind\":\"status\"}\n" {
			_, _ = fmt.Fprintln(conn, `{"kind":"running","port":4321}`)
		}
	}()
	origin, err := (Client{Dir: dir}).Origin(t.Context())
	if err != nil || origin != "http://127.0.0.1:4321" {
		t.Fatal(origin, err)
	}
}
