package filesystem

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/gonnafaraway/pi-go/internal/domain/execution"
)

type OpenOptions struct{ Directory, Regular, NoFollow bool }

// OpenChecked verifies the opened descriptor still refers to the inspected file.
func OpenChecked(path string, options OpenOptions) (*os.File, os.FileInfo, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if options.NoFollow && st.Mode()&os.ModeSymlink != 0 {
		return nil, nil, &execution.Error{Code: "SYMLINK", Path: path, Message: "final path is a symbolic link"}
	}
	if st.Mode()&os.ModeSymlink != 0 {
		st, err = os.Stat(path)
		if err != nil {
			return nil, nil, err
		}
	}
	if options.Directory && !st.IsDir() {
		return nil, nil, &execution.Error{Code: "ENOTDIR", Path: path, Message: "not a directory"}
	}
	if options.Regular && !st.Mode().IsRegular() {
		if st.IsDir() {
			return nil, nil, syscall.EISDIR
		}
		return nil, nil, &execution.Error{Code: "NOT_REGULAR", Path: path, Message: "not a regular file"}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) {
		_ = f.Close()
		return nil, nil, syscall.EINVAL
	}

	return f, actual, nil
}

type WriteOptions struct{ Parents, Append, Keep bool }

// Write returns an open descriptor only when the caller requests chunked writes.
func Write(path string, data []byte, options WriteOptions) (*os.File, error) {
	if options.Parents {
		if err := MkdirParents(filepath.Dir(path)); err != nil {
			return nil, err
		}
	}
	flags := os.O_CREATE | os.O_WRONLY
	if options.Append {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o666)
	if err != nil {
		return nil, err
	}
	_, err = f.Write(data)

	if err == nil && options.Keep {
		return f, nil
	}
	return nil, errors.Join(err, f.Close())
}

func SyncFile(path string) error {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return &execution.Error{Code: "EISDIR", Path: path, Message: "cannot sync a directory as a file"}
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

func Read(f *os.File, length int, offset *int64) ([]byte, error) {
	if length < 0 || offset != nil && *offset < 0 {
		return nil, syscall.EINVAL
	}
	buf := make([]byte, length)
	var n int
	var err error
	if offset == nil {
		n, err = f.Read(buf)
	} else {
		n, err = f.ReadAt(buf, *offset)
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return buf[:n], err
}
