package filesystem

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/gonnafaraway/pi-go/internal/api/domain/execution"
)

// Pi's Windows daemon uses the creation FILETIME as its identity hint.
func Identity(stat os.FileInfo) (uint64, uint64) {
	raw, ok := stat.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return 0, 0
	}
	return 0, uint64(raw.CreationTime.HighDateTime)<<32 | uint64(raw.CreationTime.LowDateTime)
}

func SyncDirectory(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return &execution.Error{Code: "ENOTDIR", Syscall: "open", Path: path, Message: "not a directory"}
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	if err = windows.FlushFileBuffers(handle); err != nil {
		return &os.PathError{Op: "fsync", Path: path, Err: err}
	}
	return nil
}
