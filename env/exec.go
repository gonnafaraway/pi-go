package env

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/processgroup"
)

type commandOptions struct {
	Command        *string
	Argv           []string
	CWD, ShellPath string
	Env            map[string]string
	InheritEnv     *bool
	Spill, Window  json.RawMessage
}
type output struct {
	id     uint32
	send   func(Frame) error
	stream string
	tail   []byte
}

func (o *output) Write(p []byte) (int, error) {
	n := len(p)
	if len(o.tail) > 0 {
		p = append(o.tail, p...)
		o.tail = nil
	}
	end := len(p)
	for end > 0 && len(p)-end < utf8.UTFMax && !utf8.RuneStart(p[end-1]) {
		end--
	}
	if end > 0 && !utf8.FullRune(p[end-1:]) {
		o.tail = append([]byte(nil), p[end-1:]...)
		p = p[:end-1]
	}
	if len(p) > 0 {
		if err := o.emit(p); err != nil {
			return 0, err
		}
	}
	return n, nil
}
func (o *output) emit(p []byte) error {
	data := []byte(strings.ToValidUTF8(string(p), "�"))
	meta, _ := json.Marshal(object{"kind": "output", "stream": o.stream})
	return o.send(Frame{Event, o.id, meta, data})
}

func shellArgs(shell, command string) []string {
	if runtime.GOOS == "windows" {

		name := strings.ToLower(filepath.Base(shell))
		if strings.HasPrefix(name, "powershell") || strings.HasPrefix(name, "pwsh") {
			return []string{shell, "-NoProfile", "-NonInteractive", "-Command", command}
		}
		if name == "cmd.exe" || name == "cmd" {
			return []string{shell, "/d", "/c", command}
		}
	}
	return nil
}

func execFrame(parent context.Context, id uint32, q operation, send func(Frame) error) Frame {
	fail := func(code, msg string) Frame {
		raw, _ := json.Marshal(Error{Code: code, Message: msg})
		return Frame{Type: Failure, ID: id, JSON: raw}
	}
	if (q.Command == nil) == (len(q.Argv) == 0) || !filepath.IsAbs(q.CWD) {
		return fail("EINVAL", "expected command or argv and an absolute cwd")
	}
	if len(q.Spill) > 0 || len(q.Window) > 0 {
		return fail("ENOTSUP", "spill and output windows are unavailable")
	}
	args := q.Argv
	if q.Command != nil {
		args = shellArgs(q.ShellPath, *q.Command)
	}
	ctx := parent
	if q.TimeoutMS != nil {
		if *q.TimeoutMS < 0 {
			return fail("EINVAL", "negative timeout")
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parent, time.Duration(min(*q.TimeoutMS, 2147483647))*time.Millisecond)
		defer cancel()
	}
	environ := []string{}
	if q.InheritEnv == nil || *q.InheritEnv {
		environ = os.Environ()
	}
	for k, v := range q.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") {
			return fail("EINVAL", "invalid environment variable")
		}
		environ = append(environ, k+"="+v)
	}
	var cmd *exec.Cmd
	if len(args) == 0 {
		var err error
		cmd, err = tools.BashCommand(q.ShellPath, *q.Command, environ)
		if err != nil {
			return fail("shell_unavailable", err.Error())
		}
	} else {
		cmd = exec.Command(args[0], args[1:]...)
		cmd.Env = environ
	}
	cmd.Dir = q.CWD
	stdout := &output{id: id, send: send, stream: "stdout"}
	stderr := &output{id: id, send: send, stream: "stderr"}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	if ctx.Err() != nil {
		return fail("aborted", ctx.Err().Error())
	}
	cleanup, err := processgroup.Start(cmd)
	if err != nil {
		if q.Command != nil && errors.Is(err, exec.ErrNotFound) {
			return fail("shell_unavailable", err.Error())
		}
		return fail("spawn_error", err.Error())
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-ctx.Done():
		cleanup()
		<-done
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail("timeout", "command timed out")
		}
		if !errors.Is(context.Cause(parent), errKill) {
			return fail("aborted", "command aborted")
		}
	case err = <-done:
		cleanup()
		if err != nil && cmd.ProcessState == nil {
			return fail("unknown", err.Error())
		}
	}
	for _, stream := range []*output{stdout, stderr} {
		if len(stream.tail) > 0 {
			_ = stream.emit(stream.tail)
		}
	}
	raw, _ := json.Marshal(object{"exitCode": cmd.ProcessState.ExitCode()})
	return Frame{Type: Result, ID: id, JSON: raw}
}

var errKill = errors.New("killed")
