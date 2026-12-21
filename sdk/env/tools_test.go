package env_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/env"
)

func TestPipeProcess(t *testing.T) {
	if os.Getenv("PI_ENV_PIPE_HELPER") != "yes" {
		return
	}
	if err := env.Serve(context.Background(), os.Stdin, os.Stdout, os.Args[len(os.Args)-1]); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestAgentEnvironment(t *testing.T) {
	t.Setenv("PI_ENV_PIPE_HELPER", "yes")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c, err := env.Start(ctx, exe, "-test.run=^TestPipeProcess$", "--")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	dir := t.TempDir()
	shell, cmd := "bash", "cat demo.txt"
	if runtime.GOOS == "windows" {
		shell = "powershell"
		cmd = "Get-Content demo.txt"
	}
	remote, err := c.Tools(dir, "read", "edit", "write", "bash", shell)
	if err != nil {
		t.Fatal(err)
	}
	var tools pi.Tools = remote
	run := func(name, arg string) string {
		t.Helper()
		got, err := tools.Execute(ctx, name, json.RawMessage(arg))
		if err != nil {
			t.Fatal(name, err)
		}
		return got
	}
	run("write", `{"path":"demo.txt","content":"first\r\nsecond\r\n"}`)
	if got := run("read", `{"path":"demo.txt","offset":2}`); got != "second\r\n" {
		t.Fatal(got)
	}
	run("edit", `{"path":"demo.txt","edits":[{"oldText":"second","newText":"fixed"}]}`)
	data, err := os.ReadFile(filepath.Join(dir, "demo.txt"))
	if err != nil || string(data) != "first\r\nfixed\r\n" {
		t.Fatal(string(data), err)
	}
	raw, _ := json.Marshal(map[string]string{"command": cmd})
	if got := run(shell, string(raw)); !strings.Contains(got, "fixed") {
		t.Fatal(got)
	}
	if runtime.GOOS == "windows" {
		if got := run("bash", `{"command":"cat demo.txt"}`); !strings.Contains(got, "fixed") {
			t.Fatal(got)
		}
	}
	if _, err = tools.Execute(ctx, "grep", nil); err == nil {
		t.Fatal("disabled tool ran")
	}
}
