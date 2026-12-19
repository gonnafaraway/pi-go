//go:build unix

package processgroup

import (
	"os/exec"
	"syscall"
)

// Start launches a command and returns a cleanup function for its process group.
// Call cleanup once, on cancellation or after Wait.
func Start(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }, nil
}
