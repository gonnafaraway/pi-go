package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

// TestRepairProject scripts only the model. All file operations, compilation,
// failed tests, edits, retries and session writes use production code.
func TestRepairProject(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	agentDir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	t.Setenv("GOWORK", "off")
	t.Setenv("PI_SESSION_ID", "stale")
	t.Setenv("PI_SESSION_FILE", "old")
	t.Setenv("GOPROXY", "off")
	for path, data := range map[string]string{
		"go.mod":      "module example.org/repair\n\ngo 1.22\n",
		"sum.go":      "package repair\nfunc sum(a,b int) int { return a-b }\n",
		"sum_test.go": "package repair\nimport (\"testing\";\"os\";\"path/filepath\")\nfunc TestSum(t *testing.T){if os.Getenv(\"PI_SESSION_ID\")==\"\"||os.Getenv(\"PI_SESSION_ID\")==\"stale\"||filepath.Base(os.Getenv(\"PI_SESSION_FILE\"))!=\"repair.jsonl\"||os.Getenv(\"PI_MODEL\")!=\"repair-model\"||os.Getenv(\"PI_PROVIDER\")!=\"openai\"||os.Getenv(\"PI_REASONING_LEVEL\")!=\"high\"{t.Fatal(\"wrong session environment\")};if sum(4,3)!=7{t.Fatal(\"incorrect sum\")}}\n",
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	shell := "bash"
	if runtime.GOOS == "windows" {
		shell = "powershell"
	}
	type step struct{ want, name, args string }
	steps := []step{
		{"Repair sum", shell, `{"command":"go test -count=1 -v .","timeout":60}`},
		{"incorrect sum", "read", `{"path":"sum.go","offset":"1"}`},
		{"return a-b", "edit", `{"path":"sum.go","edits":{"oldText":"return a-b","newText":"return a+b"}}`},
		{"sum.go", shell, `{"command":"go test -count=1 -v .","timeout":60}`},
		{"--- PASS: TestSum", "", ""},
	}
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			t.Error(err)
			http.Error(w, "invalid request", 400)
			return
		}
		i := int(count.Add(1)) - 1
		if i >= len(steps) {
			t.Error("unexpected model request")
			http.Error(w, "unexpected request", 400)
			return
		}
		current := steps[i]
		last := body.Messages[len(body.Messages)-1]
		if !strings.Contains(last.Content, current.want) || i > 0 && last.Role != "tool" {
			t.Errorf("step %d: unexpected message %+v", i, last)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if current.name != "" {
			_, _ = fmt.Fprintf(
				w,
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"step%d\",\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\n",
				i,
				current.name,
				current.args,
			)
		} else {
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Repaired"}}]}`)
		}
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	in, err := os.CreateTemp(agentDir, "input")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	log := filepath.Join(agentDir, "repair.jsonl")
	var out, stderr bytes.Buffer
	argv := []string{
		"--provider",
		"openai",
		"--model",
		"repair-model",
		"--thinking",
		"high",
		"--api-key",
		"unit-test",
		"--base-url",
		server.URL + "/v1",
		"--no-context-files",
		"--tools",
		"read,edit," + shell,
		"--session",
		log,
		"-p",
		"Repair sum",
	}
	err = app.Run(t.Context(), argv, in, &out, &stderr)
	if err != nil || out.String() != "Repaired\n" || int(count.Load()) != len(steps) {
		t.Fatal(err, out.String(), stderr.String())
	}
	result, err := os.ReadFile("sum.go")
	if err != nil || !bytes.Contains(result, []byte("return a+b")) {
		t.Fatal(err, string(result))
	}
	saved, err := session.Load(log)
	if err != nil {
		t.Fatal(err)
	}
	history := saved.History()
	if len(history) != 10 || !history[2].IsError || history[8].IsError {
		t.Fatalf("expected a failed test followed by a successful retry, got %d messages", len(history))
	}
}
