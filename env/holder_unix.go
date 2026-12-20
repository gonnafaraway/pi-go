//go:build !windows

package env

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

func holderUser() (string, error) { return strconv.Itoa(os.Geteuid()), nil }

func privateFolder(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0o077 == 0
}

func (p holderPath) address() string { return filepath.Join(p.folder, p.id+".sock") }
func (p holderPath) removeAddress()  { _ = os.Remove(p.address()) }

func (p holderPath) listen() (net.Listener, error) {
	return net.Listen("unix", p.address())
}

func (p holderPath) dial(ctx context.Context) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", p.address())
}

func startHolderProcess(makeCommand func() *exec.Cmd) (*exec.Cmd, error) {
	cmd := makeCommand()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, cmd.Start()
}

func checkPeer(conn net.Conn, _ bool) error {
	raw, err := conn.(*net.UnixConn).SyscallConn()
	if err != nil {
		return err
	}
	ok := false
	if err := raw.Control(func(fd uintptr) { ok = sameUser(int(fd)) }); err != nil {
		return err
	}
	if !ok {
		return os.ErrPermission
	}
	return nil
}
