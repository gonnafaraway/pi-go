//go:build unix

package filesystem

import (
	"os"
	"syscall"
)

func Identity(stat os.FileInfo) (uint64, uint64) {
	raw, ok := stat.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return uint64(raw.Dev), uint64(raw.Ino) //nolint:unconvert // Field widths and signedness depend on the target OS.
}

func SyncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	stat, err := dir.Stat()
	if err != nil {
		return err
	}
	if !stat.IsDir() {
		return &os.PathError{Op: "open", Path: path, Err: syscall.ENOTDIR}
	}
	return dir.Sync()
}
