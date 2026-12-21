//go:build !windows

package env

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

type nativeTerminal struct {
	*os.File
	cmd *exec.Cmd
	pid int
}

func terminalSize(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}
}

func startTerminal(q operation, environ []string) (*nativeTerminal, error) {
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
			return &nativeTerminal{File: os.NewFile(uintptr(fd), master.Name()), cmd: cmd, pid: cmd.Process.Pid}, nil
		}
		_ = unix.Close(fd)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return nil, err
}

func (t *nativeTerminal) resize(cols, rows int) error {
	return pty.Setsize(t.File, terminalSize(cols, rows))
}

func (t *nativeTerminal) foreground() object {
	group, err := unix.IoctlGetInt(int(t.Fd()), unix.TIOCGPGRP)
	if err != nil || group <= 0 {
		return object{"kind": "unknown"}
	}
	if group == t.pid {
		return object{"kind": "program"}
	}
	front := object{"kind": "job", "pid": group, "name": nil}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", group)); err == nil {
		front["name"] = strings.TrimSpace(string(data))
	}
	return front
}

func (t *nativeTerminal) kill() {
	_ = unix.Kill(-t.pid, unix.SIGKILL)
	_ = t.cmd.Process.Kill()
}

func (t *nativeTerminal) wait() (int, error) {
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
