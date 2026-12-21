package execution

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

	"github.com/gonnafaraway/pi-go/internal/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/processgroup"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

type commandOptions struct {
	Command        *string
	Argv           []string
	CWD, ShellPath string
	Env            map[string]string
	InheritEnv     *bool
	Spill          *spillOptions
	Window         *windowOptions
}
type output struct {
	sink   *outputSink
	stream string
	tail   []byte
}

func (o *output) Write(p []byte) (int, error) {
	o.sink.mu.Lock()
	defer o.sink.mu.Unlock()
	o.sink.preserve(p)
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
	return o.sink.push(o.stream, data)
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

func (q commandOptions) environment() ([]string, error) {
	environ := []string{}
	if q.InheritEnv == nil || *q.InheritEnv {
		environ = os.Environ()
	}
	for k, v := range q.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(v, 0) {
			return nil, errors.New("invalid environment variable")
		}
		environ = append(environ, k+"="+v)
	}
	return environ, nil
}

func execFrame(parent context.Context, id uint32, q operation, send func(pienv.Frame) error) pienv.Frame {
	sink := &outputSink{id: id, send: send, window: q.Window, spill: q.Spill}
	fail := func(code, msg string) pienv.Frame {
		raw, _ := json.Marshal(pienv.Error{Code: code, Message: msg, SpillPath: sink.path})
		return pienv.Frame{Type: pienv.Failure, ID: id, JSON: raw}
	}
	if (q.Command == nil) == (len(q.Argv) == 0) || !filepath.IsAbs(q.CWD) {
		return fail("EINVAL", "expected command or argv and an absolute cwd")
	}
	if q.Window != nil &&
		(q.Window.MaxBytes > pienv.MaxFrame/8 || q.Window.MaxLines > pienv.MaxFrame || q.Window.MinIntervalMS > 2147483647) {
		return fail("EINVAL", "output window too large")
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
	environ, err := q.environment()
	if err != nil {
		return fail("EINVAL", err.Error())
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
	stdout := &output{sink: sink, stream: "stdout"}
	stderr := &output{sink: sink, stream: "stderr"}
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
	var cancelled bool
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-ctx.Done():
		cleanup()
		<-done
		cancelled = !errors.Is(context.Cause(parent), errKill)
	case err = <-done:
		cleanup()
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, stream := range []*output{stdout, stderr} {
		if len(stream.tail) > 0 {
			sink.err = errors.Join(sink.err, stream.emit(stream.tail))
		}
	}
	sink.close()
	if cancelled {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail("timeout", "command timed out")
		}
		return fail("aborted", "command aborted")
	}
	if sink.err != nil {
		return fail("unknown", sink.err.Error())
	}
	if err != nil && cmd.ProcessState == nil {
		return fail("unknown", err.Error())
	}
	result := object{"exitCode": cmd.ProcessState.ExitCode()}
	if sink.path != "" {
		result["spillPath"] = sink.path
	}
	raw, _ := json.Marshal(result)
	return pienv.Frame{Type: pienv.Result, ID: id, JSON: raw}
}

var errKill = errors.New("killed")
