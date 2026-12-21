//go:build livebench

package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/local/codemode"
	"github.com/gonnafaraway/pi-go/internal/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/service/toolsearch"
	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

type liveCatalog []agent.Tool

func (c liveCatalog) Definitions() []agent.Tool { return c }
func (liveCatalog) Execute(context.Context, string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("metadata only")
}

// Use generated content as tool input. The graph and policy checks are
// deterministic, so this measures execution rather than autonomous planning.
func TestLiveToolPipeline(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, port := range []int{19161, 19162} {
		c := liveClient(port)
		t.Run(c.Model, func(t *testing.T) {
			label, err := generate(t.Context(), c, "Reply with just the word READY")
			if err != nil || label != "READY" {
				t.Fatal(label, err)
			}
			base, err := tools.New("read", "")
			if err != nil {
				t.Fatal(err)
			}
			code := codemode.New(base)
			const name = "mcp__repo__status"
			catalog := liveCatalog{{Name: name, Description: label}, {Name: "mcp__other__status", Description: label}}
			search := toolsearch.New(catalog, map[string]string{name: "deferred", catalog[1].Name: "deferred"}, true)
			query, err := json.Marshal(map[string]string{"namespace": "repo", "query": label})
			if err != nil {
				t.Fatal(err)
			}
			defs := append(code.Definitions(), search.Definitions()...)
			found, err := search.Execute(t.Context(), "tool_search", query)
			if err != nil || !strings.Contains(found, name) || strings.Contains(found, "mcp__other") {
				t.Fatal(found, err)
			}
			if _, err := base.Execute(t.Context(), "read", json.RawMessage(`{"path":" "}`)); err == nil {
				t.Fatal("blank path accepted")
			}
			for _, file := range []string{"a.txt", "b.txt"} {
				if err := os.WriteFile(file, []byte(label+"-"+file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			args := json.RawMessage(
				`{"code":"return await batch([{id:'a',name:'read',args:{path:'a.txt'}},{id:'b',name:'read',args:{path:'b.txt'}},{id:'again',name:'read',args:{path:'a.txt'},after:['a','b']}])"}`,
			)
			result, err := code.Execute(t.Context(), "codemode", args)
			if err != nil || strings.Count(result, "READY-a.txt") != 2 || strings.Count(result, "READY-b.txt") != 1 {
				t.Fatal(result, err)
			}
			if err := os.WriteFile("a.txt", []byte("FRESH-a.txt"), 0o600); err != nil {
				t.Fatal(err)
			}
			updated, err := base.Execute(t.Context(), "read", json.RawMessage(`{"path":"a.txt"}`))
			if err != nil || updated != "FRESH-a.txt" {
				t.Fatal(updated, err)
			}
			for _, d := range defs {
				if d.Name == "codemode" && !strings.Contains(d.Description, "batch(") ||
					d.Name == "tool_search" && !strings.Contains(d.Description, "namespace") {
					t.Fatal(d.Description)
				}
			}
			// Exercise the real provider payload with both example-bearing definitions.
			reply, err := c.Complete(
				t.Context(),
				[]agent.Message{
					{
						Role: "user",
						Content: agent.Text(
							"Do not call tools. What status word appears in every filename result? " + result,
						),
					},
				},
				defs,
				nil,
			)
			if err != nil || len(reply.Content) == 0 {
				t.Fatal(err)
			}
			t.Logf("batch and namespace verified, follow-up model output %q", reply.Content[0].Text)
		})
	}
}

// Only the test's fixed verifier can execute. No shell definition is exposed
// to the model, and a response containing a tool call is rejected.
func TestLiveRoutingAndVerification(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	profile := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", profile)
	t.Setenv("PI_PROVIDER", "bench")
	t.Setenv("PI_MODEL", "")
	t.Setenv("PI_API_KEY", "")
	selected := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		delete(body, "tools")
		delete(body, "tool_choice")
		model, _ := body["model"].(string)
		selected <- model
		port := 19161
		if model == "qwen3-1.7b" {
			port = 19162
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		req, err := http.NewRequestWithContext(
			r.Context(),
			http.MethodPost,
			liveClient(port).BaseURL+"/chat/completions",
			bytes.NewReader(raw),
		)
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := liveClient(port).HTTP.Do(req)
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != 200 || bytes.Contains(data, []byte("tool_calls")) {
			t.Errorf("unexpected inference response: %s %v", resp.Status, err)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	models := fmt.Sprintf(
		`{"providers":{"bench":{"api":"openai-completions","apiKey":"test","baseUrl":"%s/v1","models":[{"id":"qwen3-0.6b","contextWindow":8192,"maxTokens":64},{"id":"qwen3-1.7b","contextWindow":8192,"maxTokens":64}]}}}`,
		server.URL,
	)
	for file, content := range map[string]string{"models.json": models, "settings.json": `{"defaultProvider":"bench","defaultModel":"qwen3-0.6b"}`} {
		if err := os.WriteFile(filepath.Join(profile, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []string{"qwen3-0.6b", "qwen3-1.7b", "qwen3-0.6b"} {
		prompt := "Reply with just the word READY"
		if i == 1 {
			prompt = strings.Repeat("note\n", 101) + prompt
		}
		command := "exit 0"
		if i == 2 {
			command = "exit 7"
		}
		shell := "bash"
		if runtime.GOOS == "windows" {
			shell = "powershell"
		}
		path := filepath.Join(dir, fmt.Sprintf("trial-%d.jsonl", i))
		argv := []string{
			"--offline",
			"--no-session",
			"--no-extensions",
			"--no-mcp",
			"--no-skills",
			"--no-context-files",
			"--no-approve",
			"--provider",
			"bench",
			"--tools",
			shell,
			"--system-prompt",
			"Return the requested word only.",
			"--complex-model",
			"qwen3-1.7b",
			"--verify-command",
			command,
			"--metrics",
			path,
			"-p",
			prompt,
		}
		in, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		err = app.Run(t.Context(), argv, in, &out, &stderr)
		_ = in.Close()
		if (err == nil) != (i != 2) || i == 2 && !strings.Contains(err.Error(), "verification failed") {
			t.Fatalf("step %d: %v %s", i, err, stderr.String())
		}
		select {
		case got := <-selected:
			if got != want {
				t.Fatalf("got %s, expected %s", got, want)
			}
		default:
			t.Fatal("no inference")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var report metrics.Report
		if err := json.Unmarshal(data, &report); err != nil {
			t.Fatal(err)
		}
		if report.Verified == nil || *report.Verified != (i != 2) || report.TTFT == nil || report.Calls != 1 ||
			report.Input == nil ||
			report.Output == nil ||
			report.PeakRSS == nil {
			t.Fatalf("incomplete metrics %s", data)
		}
		t.Logf(
			"model %s, verifier %q, answer %q, usage %d/%d",
			want,
			command,
			out.String(),
			*report.Input,
			*report.Output,
		)
	}
}
