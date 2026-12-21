package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
)

func TestExtensionProviderStartup(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("PI_PROVIDER", "")
	t.Setenv("PI_MODEL", "")
	t.Setenv("PI_API_KEY", "")
	t.Setenv("FIXTURE_KEY", "local-fixture-credential")
	requests := make(chan string, 5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer local-fixture-credential" ||
			r.Header.Get("X-Fixture") != "ok" {
			t.Error("wrong route or headers", r.URL.Path)
		}
		var req struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		requests <- req.Model
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	src := fmt.Sprintf(`export default function(pi: any) {
		pi.registerProvider("removed",{baseUrl:"invalid"});
		pi.unregisterProvider("removed");
		pi.registerProvider("fixture",{
			api:"openai-completions",baseUrl:%q,apiKey:"$FIXTURE_KEY",headers:{"X-Fixture":"ok"},
			models:[{id:"first",contextWindow:12000},{id:"second",name:"Recommended",contextWindow:24000}],
			getDefaultModelId(){return "second"}
		});
	}`, server.URL+"/v1")
	file := filepath.Join(dir, "fixture.ts")
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		in, err := os.CreateTemp(dir, "stdin")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = in.Close() }()
		var out, diagnostic bytes.Buffer
		argv := append([]string{"--offline", "--no-session", "-e", file}, args...)
		if err := app.Run(t.Context(), argv, in, &out, &diagnostic); err != nil {
			t.Fatal(err, diagnostic.String())
		}
		if strings.Contains(out.String()+diagnostic.String(), "local-fixture-credential") {
			t.Fatal("key leaked")
		}
		return out.String()
	}
	if list := run(
		"--list-models",
		"fixture/",
	); !strings.Contains(
		list,
		"fixture\tsecond\topenai-completions\t24000",
	) ||
		strings.Count(list, "fixture\t") != 2 {
		t.Fatal(list)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--provider", "fixture", "-p", "hello"}, "second"},
		{[]string{"--model", "fixture/first", "-p", "hello"}, "first"},
	} {
		if got := run(tc.args...); got != "ok\n" {
			t.Fatal(got)
		}
		select {
		case got := <-requests:
			if got != tc.want {
				t.Fatalf("expected %q got %q", tc.want, got)
			}
		default:
			t.Fatal("missing call")
		}
	}
}
