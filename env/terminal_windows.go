package env

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/charmbracelet/x/conpty"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type nativeTerminal struct {
	*conpty.ConPty
	handle windows.Handle
	pid    int
}

func loginShell() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\OpenSSH`, registry.QUERY_VALUE)
	if err == nil {
		shell, _, readErr := key.GetStringValue("DefaultShell")
		_ = key.Close()
		if readErr == nil && shell != "" {
			return shell
		}
	}
	for _, name := range []string{"pwsh.exe", "powershell.exe", os.Getenv("ComSpec")} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return "cmd.exe"
}

func startTerminal(q operation, environ []string) (*nativeTerminal, error) {
	args := q.Argv
	if len(args) == 0 {
		args = []string{loginShell()}
	}
	exe := exec.Command(args[0])
	if exe.Err != nil {
		return nil, exe.Err
	}
	device, err := conpty.New(q.Cols, q.Rows, 0)
	if err != nil {
		return nil, err
	}
	pid, handle, err := device.Spawn(exe.Path, args, &syscall.ProcAttr{Dir: q.CWD, Env: environ})
	if err != nil {
		_ = device.Close()
		return nil, err
	}
	return &nativeTerminal{ConPty: device, pid: pid, handle: windows.Handle(handle)}, nil
}

func (t *nativeTerminal) resize(cols, rows int) error { return t.Resize(cols, rows) }
func (t *nativeTerminal) foreground() object          { return object{"kind": "unknown"} }
func (t *nativeTerminal) kill()                       { _ = windows.TerminateProcess(t.handle, 1) }
func (t *nativeTerminal) wait() (int, error) {
	if _, err := windows.WaitForSingleObject(t.handle, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err := windows.GetExitCodeProcess(t.handle, &code)
	return int(code), err
}

func (t *nativeTerminal) Close() error {
	_ = windows.CloseHandle(t.handle)
	return t.ConPty.Close()
}
