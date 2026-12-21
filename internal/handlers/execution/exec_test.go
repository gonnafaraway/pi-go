package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestExecChild(t *testing.T) {
	if os.Getenv("PI_ENV_PROCESS_FIXTURE") != "test" {
		return
	}
	_, _ = fmt.Fprint(os.Stdout, "hello 数据")
	_, _ = fmt.Fprint(os.Stderr, "diagnostic")
	if os.Getenv("WAIT_TEST") == "yes" {
		time.Sleep(time.Minute)
	}
	os.Exit(7)
}

// Child test binaries write a diagnostic to stderr on exit when coverage
// is enabled without an output directory. Isolate that output without
// inheriting the caller's environment or filtering the protocol bytes.
func fixtureEnv(t *testing.T, vars map[string]string) map[string]string {
	t.Helper()
	if testing.CoverMode() != "" {
		vars["GOCOVERDIR"] = t.TempDir()
	}
	return vars
}

func TestExecution(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	server, client := net.Pipe()
	go func() { _ = Serve(ctx, server, server, "test"); _ = server.Close() }()
	c, err := pienv.Connect(ctx, client, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	vars := fixtureEnv(t, map[string]string{"PI_ENV_PROCESS_FIXTURE": "test"})
	spec := object{
		"argv":       []string{exe, "-test.run=^TestExecChild$"},
		"cwd":        t.TempDir(),
		"env":        vars,
		"inheritEnv": false,
	}
	streams := map[string]string{}
	var result struct{ ExitCode int }
	_, err = c.Call(ctx, "exec", spec, nil, &result, func(f pienv.Frame) {
		var meta struct{ Stream string }
		if e := json.Unmarshal(f.JSON, &meta); e != nil {
			t.Error(e)
		}
		streams[meta.Stream] += string(f.Data)
	})
	if err != nil || result.ExitCode != 7 || !strings.Contains(streams["stdout"], "hello 数据") ||
		streams["stderr"] != "diagnostic" {
		t.Fatal(result, streams, err)
	}
	vars["WAIT_TEST"] = "yes"
	spec["timeoutMs"] = 250
	_, err = c.Call(ctx, "exec", spec, nil, nil, nil)
	var remote *pienv.Error
	if !errors.As(err, &remote) || remote.Code != "timeout" {
		t.Fatal(err)
	}
	delete(spec, "timeoutMs")
	run, abort := context.WithCancel(ctx)
	defer abort()
	_, err = c.Call(run, "exec", spec, nil, nil, func(pienv.Frame) { abort() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = c.Call(ctx, "lstat", object{"path": exe}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}
