package roam

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func (p Protocol) listenLocal(_ context.Context, dir string) (endpoint, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return endpoint{}, err
	}
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !info.IsDir() || !ok || attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return endpoint{}, errors.New("expected a private Pi data directory")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return endpoint{}, err
	}
	acl := "D:P(A;;GA;;;" + user.User.Sid.String() + ")"
	ln, err := winio.ListenPipe(p.pipeName(dir), &winio.PipeConfig{
		SecurityDescriptor: acl, InputBufferSize: 64 << 10, OutputBufferSize: 64 << 10,
	})
	if err != nil {
		return endpoint{}, err
	}
	path := filepath.Join(dir, "server.key")
	key, created, err := createPipeKey(path, acl)
	if err != nil {
		_ = ln.Close()
		return endpoint{}, err
	}
	return endpoint{Listener: ln, release: func() {
		clear(key)
		if current, err := os.Lstat(path); err == nil && os.SameFile(created, current) {
			_ = os.Remove(path)
		}
	}, prove: func(conn net.Conn, scan *bufio.Scanner) bool {
		if !scan.Scan() || len(scan.Bytes()) != 32 {
			return false
		}
		nonce := scan.Text()
		if _, err := hex.DecodeString(nonce); err != nil {
			return false
		}
		_, err := fmt.Fprintln(conn, p.proof(key, nonce))
		return err == nil
	}}, nil
}

// Create exclusively with the same user-only ACL as the pipe. A stale key
// requires operator review rather than silently replacing an unrelated file.
func createPipeKey(path, acl string) ([]byte, os.FileInfo, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, err
	}
	sd, err := windows.SecurityDescriptorFromString(acl)
	if err != nil {
		return nil, nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ,
		&sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(handle), path)
	var random [32]byte
	_, _ = rand.Read(random[:])
	key := hex.AppendEncode(nil, random[:])
	clear(random[:])
	info, err := f.Stat()
	if err == nil {
		_, err = f.Write(key)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		clear(key)
		_ = os.Remove(path)
		return nil, nil, err
	}
	return key, info, nil
}
