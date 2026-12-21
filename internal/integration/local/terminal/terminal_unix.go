//go:build !windows

package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type Device struct {
	*os.File
	cmd *exec.Cmd
	PID int
}

func terminalSize(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}
}

func Start(q Options, environ []string) (*Device, error) {
	var cmd *exec.Cmd
	if len(q.Argv) > 0 {
		cmd = exec.Command(q.Argv[0], q.Argv[1:]...)
	} else {
		shell, ok := q.Env["SHELL"]
		if !ok {
			shell = os.Getenv("SHELL")
		}
		if _, err := os.Stat(shell); err != nil {
			shell = "/bin/sh"
		}
		cmd = exec.Command(shell)
		cmd.Args[0] = "-" + filepath.Base(shell)
	}
	cmd.Dir = q.CWD
	cmd.Env = environ
	master, err := pty.StartWithSize(cmd, terminalSize(q.Cols, q.Rows))
	if err != nil {
		return nil, err
	}
	// The PTY helper uses File.Fd during setup, which can return a blocking
	// descriptor. Register a nonblocking duplicate with the Go poller. This
	// lets Close interrupt a read even if a background job still owns the slave.
	defer func() { _ = master.Close() }()
	fd, err := unix.FcntlInt(master.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err == nil {
		if err = unix.SetNonblock(fd, true); err == nil {
			return &Device{File: os.NewFile(uintptr(fd), master.Name()), cmd: cmd, PID: cmd.Process.Pid}, nil
		}
		_ = unix.Close(fd)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return nil, err
}

func (t *Device) SetSize(cols, rows int) error {
	return pty.Setsize(t.File, terminalSize(cols, rows))
}

func (t *Device) Foreground() map[string]any {
	group, err := unix.IoctlGetInt(int(t.Fd()), unix.TIOCGPGRP)
	if err != nil || group <= 0 {
		return map[string]any{"kind": "unknown"}
	}
	if group == t.PID {
		return map[string]any{"kind": "program"}
	}
	front := map[string]any{"kind": "job", "pid": group, "name": nil}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", group)); err == nil {
		front["name"] = strings.TrimSpace(string(data))
	}
	return front
}

func (t *Device) Kill() {
	_ = unix.Kill(-t.PID, unix.SIGKILL)
	_ = t.cmd.Process.Kill()
}

func (t *Device) Wait() (int, error) {
	err := t.cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, err
	}
	status := t.cmd.ProcessState
	if raw, ok := status.Sys().(syscall.WaitStatus); ok && raw.Signaled() {
		return 128 + int(raw.Signal()), nil
	}
	return status.ExitCode(), nil
}
