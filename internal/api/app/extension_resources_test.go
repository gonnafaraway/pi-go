package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func loadDiscoveryFixture(t *testing.T, dir, path string) (*sessionRuntime, *chat.Chat, *controller) {
	t.Helper()
	o, err := env.Parse(
		[]string{
			"--offline",
			"--agent-dir",
			dir,
			"--no-approve",
			"--no-mcp",
			"--no-context-files",
			"--provider",
			"ollama",
			"-e",
			path,
		},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	rt := &sessionRuntime{ctx: t.Context(), base: o, stderr: io.Discard}
	if err = rt.load(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.close)
	client := &llm.Client{Provider: "ollama", Model: "demo"}
	control := newController(client)
	c := chat.New(client, rt.current.active, new(session.Log), nil)
	rt.bind(c, control)
	return rt, c, control
}

func TestUpstreamDiscoverResources(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	base := filepath.Join(root, "packages", "coding-agent", "examples", "extensions", "dynamic-resources")
	t.Chdir(t.TempDir())
	rt, c, model := loadDiscoveryFixture(t, t.TempDir(), filepath.Join(base, "index.ts"))
	check := func() {
		t.Helper()
		if got := rt.current.library.Expand(
			"/dynamic",
		); !strings.HasPrefix(
			got,
			"Summarize the current repository structure",
		) {
			t.Fatal(got)
		}
		if got := rt.current.library.Expand(
			"/skill:dynamic-resources",
		); !strings.Contains(
			got,
			"# Dynamic Resources Skill",
		) {
			t.Fatal(got)
		}
		if !strings.Contains(model.SystemPrompt(), "Example skill loaded from resources_discover") {
			t.Fatal(model.SystemPrompt())
		}
		if !slices.Equal(rt.ThemeFiles(), []string{filepath.Join(base, "dynamic.json")}) {
			t.Fatal(rt.ThemeFiles())
		}
		if len(rt.Commands()) != 2 {
			t.Fatal(rt.Commands())
		}
		for _, cmd := range rt.Commands() {
			src := cmd.SourceInfo
			if src.Source != "extension:index" || src.BaseDir != base || src.Scope != "temporary" ||
				src.Origin != "top-level" {
				t.Fatal(cmd)
			}
		}
	}
	check()
	if err := c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestReloadBindsUIToBothExtensionVersions(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, "dialog.ts")
	save := func(code string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	save(`export default pi=>pi.on("session_shutdown",async (e,ctx)=>{
		if(ctx.hasUI) await ctx.ui.select("old "+e.reason, ["ok"]);
	})`)
	rt, c, _ := loadDiscoveryFixture(t, dir, file)
	save(`export default pi=>{
		let name="";
		pi.on("session_start",async (e,ctx)=>{
			if(ctx.hasUI) name=await ctx.ui.input("new "+e.reason,"");
		});
		pi.on("resources_discover",async (e,ctx)=>{
			if(ctx.hasUI && await ctx.ui.confirm("resources "+e.reason,"load?"))
				return {promptPaths:[name+".md"]};
		});
	}`)
	if err := os.WriteFile("chosen.md", []byte("Selected"), 0o600); err != nil {
		t.Fatal(err)
	}
	var calls []string
	ctx := agent.WithExtensionUI(t.Context(), func(_ context.Context, method string, fields map[string]any) any {
		calls = append(calls, method+" "+fields["title"].(string))
		switch method {
		case "select":
			return "ok"
		case "input":
			return "chosen"
		default:
			return true
		}
	})
	if err := c.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"select old reload", "input new reload", "confirm resources reload"}
	if !slices.Equal(calls, want) || rt.current.library.Expand("/chosen") != "Selected" {
		t.Fatal(calls, rt.CommandNames())
	}
}

func TestDiscoverResourcesAfterSessionStart(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	file := filepath.Join(dir, "слово #1.ts")
	for path, body := range map[string]string{
		file: `import {dirname,join} from "node:path";
    import {fileURLToPath} from "node:url";
    export default pi=>{
     let ready=false;
     pi.on("session_start",()=>{ready=true});
     pi.on("resources_discover",()=>{throw Error("broken listener")});
     pi.on("resources_discover",e=>{
      if(!ready||e.cwd==="")throw Error("early discovery");
      return {promptPaths:[e.reason+".md"]};
     });
     pi.on("resources_discover",()=>({promptPaths:[join(dirname(fileURLToPath(import.meta.url)),"always.md")]}));
    }`,
		"startup.md":                    "start $1",
		"reload.md":                     "again $1",
		filepath.Join(dir, "always.md"): "saved $1",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rt, c, _ := loadDiscoveryFixture(t, dir, file)
	if rt.current.library.Expand("/startup hi") != "start hi" ||
		rt.current.library.Expand("/always value") != "saved value" {
		t.Fatal(rt.CommandNames())
	}
	if err := c.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rt.current.library.Expand("/startup hi") != "/startup hi" ||
		rt.current.library.Expand("/reload hi") != "again hi" ||
		rt.current.library.Expand("/always value") != "saved value" {
		t.Fatal(rt.CommandNames())
	}
}
