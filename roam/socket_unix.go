//go:build !windows

package roam

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
)

func dial(ctx context.Context, dir string) (net.Conn, error) {
	path := filepath.Join(dir, "server.sock")
	limit := 103
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		// Node can bind a full 108-byte pathname. Go reserves the final NUL,
		// so shorten that one boundary case through a live directory handle.
		limit = 107
		if len(path) == 108 {
			folder, err := os.Open(dir)
			if err != nil {
				return nil, err
			}
			defer func() { _ = folder.Close() }()
			path = fmt.Sprintf("/proc/self/fd/%d/server.sock", folder.Fd())
		}
	}
	if len(path) > limit {
		base, err := linkParent(ctx)
		if err != nil {
			return nil, err
		}
		canonical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, err
		}
		path, err = shortSocket(base, canonical, limit)
		if err != nil {
			return nil, err
		}
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", path)
}

// POSIX Pi Roam relies on the socket's private data directory.
func verify(string, net.Conn, *bufio.Scanner) error { return nil }
