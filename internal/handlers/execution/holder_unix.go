//go:build !windows

package execution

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

func (p holderPath) listen() (*holderListener, error) {
	// Publish only an already listening socket. Closing an older listener
	// must never unlink the name of its replacement.
	draft := filepath.Join(p.folder, p.id+".bind")
	_ = os.Remove(draft)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: draft, Net: "unix"})
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(draft)
	if err == nil {
		err = os.Rename(draft, p.address())
	}
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	ln.SetUnlinkOnClose(false)
	return &holderListener{Listener: ln, socket: info}, nil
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
