package execution

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func currentSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

func holderUser() (string, error) {
	sid, err := currentSID()
	return hashPrefix(sid), err
}

func privateFolder(info os.FileInfo) bool {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func (p holderPath) address() string {
	return `\\.\pipe\` + filepath.Base(filepath.Dir(p.folder)) + "-" + filepath.Base(p.folder) + "-" + p.id
}

func (p holderPath) removeAddress() {}

func (p holderPath) listen() (*holderListener, error) {
	sid, err := currentSID()
	if err != nil {
		return nil, err
	}
	ln, err := winio.ListenPipe(p.address(), &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + sid + ")",
		InputBufferSize:    64 << 10, OutputBufferSize: 64 << 10,
	})
	if err != nil {
		return nil, err
	}
	return &holderListener{Listener: ln}, nil
}

func (p holderPath) dial(ctx context.Context) (net.Conn, error) {
	return winio.DialPipeAccessImpLevel(
		ctx,
		p.address(),
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		winio.PipeImpLevelIdentification,
	)
}

func startHolderProcess(makeCommand func() *exec.Cmd) (*exec.Cmd, error) {
	cmd := makeCommand()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_BREAKAWAY_FROM_JOB,
	}
	if err := cmd.Start(); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return cmd, err
	}
	// A restrictive parent job may prohibit breaking away. Retry with fresh pipes.
	cmd = makeCommand()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd, cmd.Start()
}

func checkPeer(conn net.Conn, server bool) error {
	file, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return os.ErrPermission
	}
	getPID := windows.GetNamedPipeClientProcessId
	if server {
		getPID = windows.GetNamedPipeServerProcessId
	}
	var pid uint32
	if err := getPID(windows.Handle(file.Fd()), &pid); err != nil {
		return err
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(proc) }()
	var token windows.Token
	if err := windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer func() { _ = token.Close() }()
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	sid, err := currentSID()
	if err != nil {
		return err
	}
	if user.User.Sid.String() != sid {
		return os.ErrPermission
	}
	return nil
}
