package coding

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/handlers/execution"
	remote "github.com/gonnafaraway/pi-go/internal/transport/pienv"
	"github.com/gonnafaraway/pi-go/internal/ui/tui"
)

const trustDialogExtension = `export default pi=>{
 pi.on("project_trust",async(_,ctx)=>{
  if(ctx.sessionManager||ctx.ui.editor||ctx.ui.setWidget)throw Error("unexpected capability");
  if(!ctx.hasUI){
   if(ctx.mode==="tui"||await ctx.ui.confirm("forbidden","stop")||await ctx.ui.input("forbidden"))throw Error("interactive");
   return {trusted:"no"};
  }
  if(ctx.mode!=="tui") throw Error("wrong mode");
  const level=await ctx.ui.select("Select scope",["Deny","Once"]);
  if(level!=="Once")return {trusted:"no"};
  const name=await ctx.ui.input("Enter fixture","name");
  if(name!=="демо🌍")return {trusted:"no"};
  return {trusted:await ctx.ui.confirm("Trust fixture","For this run?")?"yes":"no"};
 });
}`

func TestTrustDialogChild(t *testing.T) {
	dir := os.Getenv("PI_GO_TEST_TRUST_DIR")
	if dir == "" {
		return
	}
	ask := tui.TrustPrompt(os.Stdin, os.Stdout, os.Stderr)
	if ask == nil {
		t.Fatal("missing terminal")
	}
	ui := tui.StartupUI(os.Stdin, os.Stdout)
	p := projectTrust(
		t.Context(),
		os.Stderr,
		ask,
		newExtensionLoader(),
		func(ctx context.Context, method string, fields map[string]any) any {
			answer := ui(ctx, method, fields)
			if method == "input" && answer != "демо🌍" {
				t.Errorf("unexpected terminal input %q", answer)
			}
			return answer
		},
	)
	o, err := config.ParseWithPolicy([]string{"--agent-dir", dir, "--offline"}, io.Discard, p)
	if err != nil || o.Model != "project" {
		t.Fatal(o.Model, err)
	}
}

func TestTrustDialogTerminal(t *testing.T) {
	dir := trustFixture(t, trustDialogExtension)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	server, client := net.Pipe()
	go func() { _ = execution.Serve(ctx, server, server, "fixture"); _ = server.Close() }()
	c, err := remote.Connect(ctx, client, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	chunks := make(chan string, 256)
	term, err := c.OpenTerminal(ctx, remote.TerminalOptions{
		CWD:  cwd,
		Argv: []string{exe, "-test.run=^TestTrustDialogChild$"},
		Env: map[string]string{
			"PI_GO_TEST_TRUST_DIR": dir,
			"TERM":                 "xterm-256color",
			"GORACE":               "atexit_sleep_ms=0 log_path=trust-race",
		},
		Cols: 120,
		Rows: 25,
		OnData: func(b []byte, _ int64) {
			select {
			case chunks <- string(b):
			case <-ctx.Done():
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = term.Close() }()
	for _, step := range []struct{ title, keys string }{
		{"Select scope", "\x1b[B\r"}, {"Enter fixture", "демо🌍\r"}, {"Trust fixture", "y"},
	} {
		var received strings.Builder
		for !strings.Contains(received.String(), step.title) {
			select {
			case b := <-chunks:
				received.WriteString(b)
				if strings.Contains(received.String(), "FAIL") {
					t.Fatalf("child: %q", received.String())
				}
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %q", step.title, received.String())
			}
		}
		if _, err := term.WriteInput(ctx, []byte(step.keys)); err != nil {
			t.Fatal(err)
		}
	}
	if code, err := term.Wait(ctx); err != nil || code != 0 {
		paths, _ := filepath.Glob("trust-race.*")
		for _, path := range paths {
			data, _ := os.ReadFile(path)
			t.Log(string(data))
		}
		var tail strings.Builder
		for len(chunks) != 0 {
			tail.WriteString(<-chunks)
		}
		t.Fatalf("trust dialog child exited %d (%v): %q", code, err, tail.String())
	}
	if trusted, err := config.ProjectTrusted(dir); err != nil || trusted {
		t.Fatal("temporary decision persisted", trusted, err)
	}
}

func TestTrustDialogNonInteractive(t *testing.T) {
	dir := trustFixture(t, trustDialogExtension)
	for _, mode := range []string{"rpc", "json", "text"} {
		var notes strings.Builder
		unexpected := func(context.Context, string, map[string]any) any { t.Error("unexpected terminal UI"); return nil }
		policy := projectTrust(
			t.Context(),
			&notes,
			func(string) bool { t.Fatal("unexpected fallback"); return true },
			newExtensionLoader(),
			unexpected,
		)
		opts, err := config.ParseWithPolicy(
			[]string{"--agent-dir", dir, "--mode", mode, "-p", "--offline"},
			io.Discard,
			policy,
		)
		if err != nil || opts.Model != "global" || notes.Len() != 0 {
			t.Fatal(mode, opts.Model, notes.String(), err)
		}
	}
}
