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

func socketPath(ctx context.Context, dir string) (string, *os.File, error) {
	path := filepath.Join(dir, "server.sock")
	limit := 103
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		// Node can bind a full 108-byte pathname. Go reserves the final NUL,
		// so shorten that one boundary case through a live directory handle.
		limit = 107
		if len(path) == 108 {
			folder, err := os.Open(dir)
			if err != nil {
				return "", nil, err
			}
			return fmt.Sprintf("/proc/self/fd/%d/server.sock", folder.Fd()), folder, nil
		}
	}
	if len(path) > limit {
		base, err := linkParent(ctx)
		if err != nil {
			return "", nil, err
		}
		canonical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", nil, err
		}
		path, err = shortSocket(base, canonical, limit)
		if err != nil {
			return "", nil, err
		}
	}
	return path, nil, nil
}

func (Protocol) dial(ctx context.Context, dir string) (net.Conn, error) {
	path, folder, err := socketPath(ctx, dir)
	if err != nil {
		return nil, err
	}
	if folder != nil {
		defer func() { _ = folder.Close() }()
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", path)
}

func (Protocol) listenLocal(ctx context.Context, dir string) (endpoint, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return endpoint{}, err
	}
	if !privateDir(info) {
		return endpoint{}, os.ErrPermission
	}
	path, folder, err := socketPath(ctx, dir)
	if err != nil {
		return endpoint{}, err
	}
	if folder != nil {
		defer func() { _ = folder.Close() }()
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return endpoint{}, err
	}
	ln.SetUnlinkOnClose(false)
	file := filepath.Join(dir, "server.sock")
	created, err := os.Lstat(file)
	if err != nil {
		_ = ln.Close()
		return endpoint{}, err
	}
	return endpoint{Listener: ln, release: func() {
		if info, err := os.Lstat(file); err == nil && os.SameFile(created, info) {
			_ = os.Remove(file)
		}
	}}, nil
}

// POSIX Pi Roam relies on the socket's private data directory.
func (Protocol) verify(string, net.Conn, *bufio.Scanner) error { return nil }
