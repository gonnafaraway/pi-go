package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func trustFixture(t *testing.T, source string) string {
	t.Helper()
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	for path, body := range map[string]string{
		filepath.Join(dir, "extensions", "policy.ts"): source,
		filepath.Join(dir, "settings.json"):           `{"defaultProvider":"ollama","defaultModel":"global"}`,
		".pi/settings.json":                           `{"defaultModel":"project"}`,
		".pi/extensions/local.ts":                     `export default pi=>pi.on("project_trust",()=>({trusted:"yes",remember:true}))`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"PI_MODEL", "PI_PROVIDER", "PI_BASE_URL", "PI_API"} {
		t.Setenv(key, "")
	}
	return dir
}

func TestStartupTrust(t *testing.T) {
	dir := trustFixture(t, `export default pi=>{
  let seen=0;
  pi.on("project_trust",()=>{throw Error("failed check")});
  pi.on("project_trust",async()=>({trusted:"undecided"}));
  pi.on("project_trust",async(e,ctx)=>{
    if(e.cwd!==ctx.cwd||!e.cwd||ctx.mode!=="rpc"||ctx.hasUI)throw Error("bad context");
    seen++;
    return {trusted:"yes",remember:true};
  });
  pi.on("project_trust",()=>({trusted:"no"}));
  pi.on("session_start",(_,ctx)=>ctx.ui.notify("policy calls "+seen));
 }`)
	if _, err := env.TrustCommand(t.Context(), dir, "deny"); err != nil {
		t.Fatal(err)
	}
	var notes strings.Builder
	loader := make(extensions.Loader)
	args := []string{"--agent-dir", dir, "--mode", "rpc", "--offline", "--no-context-files"}
	o, err := env.ParseWithPolicy(args, &notes, projectTrust(t.Context(), &notes, nil, loader))
	if err != nil || o.Model != "project" || !strings.Contains(notes.String(), "failed check") {
		t.Fatal(o.Model, notes.String(), err)
	}
	approved, err := env.ProjectTrusted(dir)
	if err != nil || !approved {
		t.Fatal(approved, err)
	}
	r := sessionRuntime{ctx: t.Context(), base: o, stderr: &notes}
	if err = registerProviders(t.Context(), &o, &notes, loader); err != nil {
		t.Fatal(err)
	}
	if err = r.loadPrepared(o, loader); err != nil {
		t.Fatal(err)
	}
	defer r.close()
	r.sessionEvent(t.Context(), chat.SessionEvent{Type: "session_start", Reason: "startup"})
	if !strings.Contains(notes.String(), "policy calls 1") {
		t.Fatal(notes.String())
	}
	if err = r.load(); err != nil {
		t.Fatal(err)
	}
	r.sessionEvent(t.Context(), chat.SessionEvent{Type: "session_start", Reason: "startup"})
	if !strings.Contains(notes.String(), "policy calls 0") {
		t.Fatal(notes.String(), err)
	}
}

func TestTrustOrdering(t *testing.T) {
	for _, tc := range []struct {
		name, choice, flag, want string
		saved, called            bool
	}{
		{"project cannot approve itself", "undecided", "", "global", false, true},
		{"explicit refusal", "yes", "--no-approve", "global", false, false},
		{"explicit approval", "no", "--approve", "project", false, false},
		{"refuse saved trust", "no", "", "global", true, true},
		{"fall back to saved trust", "undecided", "", "project", true, true},
		{"session only", "yes", "", "project", false, true},
		{"disable discovery", "yes", "--no-extensions", "global", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := trustFixture(t, `export default pi=>pi.on("project_trust",(_,ctx)=>{
           ctx.ui.notify("evaluated");
           return {trusted:"`+tc.choice+`"};
        })`)
			if tc.saved {
				if _, err := env.TrustCommand(t.Context(), dir, "allow"); err != nil {
					t.Fatal(err)
				}
			}
			argv := []string{"--agent-dir", dir, "--offline", "-p"}
			if tc.flag != "" {
				argv = append(argv, tc.flag)
			}
			var notes strings.Builder
			policy := projectTrust(t.Context(), &notes, nil, make(extensions.Loader))
			o, err := env.ParseWithPolicy(argv, io.Discard, policy)
			if err != nil || o.Model != tc.want || strings.Contains(notes.String(), "evaluated") != tc.called {
				t.Fatal(o.Model, notes.String(), err)
			}
			if got, err := env.ProjectTrusted(dir); err != nil || got != tc.saved {
				t.Fatal(got, err)
			}
		})
	}
}
