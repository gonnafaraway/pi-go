//go:build !windows

package roam

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

func linkParent(ctx context.Context) (string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if runtime.GOOS == "darwin" {
		data, err := exec.CommandContext(ctx, "/usr/bin/getconf", "DARWIN_USER_TEMP_DIR").Output()
		if err != nil {
			return "", err
		}
		dir = strings.TrimSpace(string(data))
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("long Pi socket needs an absolute private runtime directory")
	}
	return dir, nil
}

func privateDir(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.IsDir() && int(stat.Uid) == os.Getuid() && info.Mode().Perm()&0o077 == 0
}

// shortSocket mirrors Pi's per-user link names. A replacement is published by
// rename so concurrent clients never see a partially written destination.
func shortSocket(parent, dir string, limit int) (string, error) {
	folder := filepath.Join(parent, "pi")
	sum := sha256.Sum256([]byte(dir))
	link := filepath.Join(folder, fmt.Sprintf("%x", sum[:8]))
	path := filepath.Join(link, "server.sock")
	if len(path) > limit {
		return "", errors.New("local socket path exceeds the platform limit even with a short link")
	}
	info, err := os.Stat(parent)
	if err != nil {
		return "", err
	}
	if !privateDir(info) {
		return "", errors.New("local socket runtime directory is not private")
	}
	if err = os.Mkdir(folder, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err = os.Lstat(folder)
	if err != nil {
		return "", err
	}
	if !privateDir(info) {
		return "", errors.New("local socket link directory is not private")
	}
	target, err := os.Readlink(link)
	if err == nil && target == dir {
		return path, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	temp := filepath.Join(folder, "."+rand.Text())
	if err = os.Symlink(dir, temp); err != nil {
		return "", err
	}
	if err = os.Rename(temp, link); err != nil {
		_ = os.Remove(temp)
		return "", err
	}
	return path, nil
}
