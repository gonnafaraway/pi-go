package filesystem

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/gonnafaraway/pi-go/internal/api/domain/execution"
)

func MkdirParents(path string) error {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return &os.PathError{Op: "mkdir", Path: path, Err: syscall.EEXIST}
	}
	return os.MkdirAll(path, 0o777)
}

func TempDirectory(prefix string) (string, error) {
	for range 100 {
		path := prefix + rand.Text()[:6]
		err := os.Mkdir(path, 0o700)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return path, err
	}
	return "", os.ErrExist
}

func RemovePath(path string, recursive, force bool) error {
	if !filepath.IsAbs(path) || filepath.Dir(filepath.Clean(path)) == filepath.Clean(path) {
		return syscall.EINVAL
	}
	st, err := os.Lstat(path)
	if force && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.IsDir() {
		if !recursive {
			return &execution.Error{Code: "ERR_FS_EISDIR", Path: path, Message: "directory removal requires recursive"}
		}
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}
