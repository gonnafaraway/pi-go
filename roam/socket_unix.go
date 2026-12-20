//go:build !windows

package roam

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
)

func dial(ctx context.Context, dir string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "server.sock"))
}

// POSIX Pi Roam relies on the socket's private data directory.
func verify(string, net.Conn, *bufio.Scanner) error { return nil }
