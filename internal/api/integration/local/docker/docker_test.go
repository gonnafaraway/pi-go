package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/evals"
)

const sampleAssertion = `{"fullName":"docs example.*","status":"passed","meta":{"eval":{"avgScore":0.5},"harness":{"run":{
"usage":{"provider":"fixture","model":"test","inputTokens":10,"outputTokens":5,"totalTokens":15,"toolCalls":1,
"metadata":{"cacheReadTokens":2,"cacheWriteTokens":3,"estimatedCostUsd":0.01}},"timings":{"totalMs":1234},
"errors":[],"artifacts":{"piSessionJsonl":"session\n"}}}}}`

func vitestReport(assertions ...string) string {
	return `{"testResults":[{"assertionResults":[` + strings.Join(assertions, ",") + `]}]}`
}

func TestVitestResults(t *testing.T) {
	task := evals.Task{
		Run: evals.Run{
			Identity: evals.Identity{EvalSet: "docs", CaseID: "example.*", Model: "fixture/test", RunNumber: 1},
			Variant:  evals.Control,
		},
	}
	for _, tc := range []struct{ from, to, outcome string }{
		{"passed", "passed", "scored"},
		{"passed", "failed", "errored"},
		{"passed", "todo", "skipped"},
		{"passed", "disabled", "skipped"},
		{"passed", "pending", "pending"},
		{"0.5", "null", "unscored"},
		{"0.5", "2", "errored"},
		{"0.5", "0", "scored"},
		{"fixture", "wrong", "errored"},
		{`"errors":[]`, `"errors":[{}]`, "errored"},
	} {
		data := vitestReport(strings.Replace(sampleAssertion, tc.from, tc.to, 1))
		result, err := ReadVitest(task, strings.NewReader(data), "")
		if err != nil || result.Outcome != tc.outcome {
			t.Error(tc, result, err)
		}
		if tc.to == "failed" &&
			(result.CacheReadTokens == nil || *result.CacheReadTokens != 2 || *result.TotalMS != 1234 || *result.EstimatedCostUSD != 0.01) {
			t.Error("missing costs")
		}
	}
	for _, data := range []string{"{", vitestReport(), vitestReport(sampleAssertion, sampleAssertion)} {
		if _, err := ReadVitest(task, strings.NewReader(data), ""); err == nil {
			t.Error("invalid report accepted")
		}
	}
}

func TestDockerWorkflow(t *testing.T) {
	root := t.TempDir()
	auth := filepath.Join(root, "auth.json")
	if err := os.WriteFile(auth, []byte(`{"fixture":{"key":"test-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d := Docker{options: DockerOptions{
		Repository: filepath.Join(root, "repo"), Artifacts: filepath.Join(root, "run"),
		AuthFile: auth, Provider: "fixture", Model: "test", Repeats: 2, Log: io.Discard,
	}}
	builds, runs := 0, 0
	d.command = func(_ context.Context, out io.Writer, args ...string) error {
		switch args[0] {
		case "build":
			builds++
			return nil
		case "image":
			_, err := fmt.Fprintf(out, "sha256:%064d", builds)
			return err
		case "run":
			if !slices.Contains(args, "--read-only") || !slices.Contains(args, "PI_EVAL_SANDBOX_UID=65532") ||
				!slices.Contains(args, "type=bind,source="+auth+",target=/run/pi-eval-secrets/auth.json,readonly") ||
				strings.Contains(strings.Join(args, " "), "test-secret") {
				t.Fatal("container arguments invalid")
			}
			mount := args[slices.Index(args, "--mount")+1]
			dir := strings.TrimSuffix(strings.TrimPrefix(mount, "type=bind,source="), ",target=/artifacts")
			if slices.Contains(args, "--discover") {
				return os.WriteFile(
					filepath.Join(dir, "discovered-tests.json"),
					[]byte(`[{"file":"/repo/packages/evals/evals/demo.docs.eval.ts","name":"docs > example.*"}]`),
					0o600,
				)
			}
			runs++
			if !slices.Contains(args, `^docs example\.\*$`) {
				t.Fatal("missing exact test filter", args)
			}
			data := vitestReport(sampleAssertion)
			if runs == 2 {
				data = strings.Replace(data, "passed", "failed", 1)
			}
			if err := os.WriteFile(filepath.Join(dir, "vitest.json"), []byte(data), 0o600); err != nil {
				return err
			}
			if runs == 2 {
				return errors.New("fixture failed")
			}
			return nil
		}
		return errors.New("unexpected command")
	}
	if err := d.build(t.Context()); err != nil {
		t.Fatal(err)
	}
	report, err := d.Evaluate(t.Context(), []string{"evals/demo.docs.eval.ts"}, "example")
	if err != nil || len(report.BlockedPairs) != 1 || runs != 4 || builds != 2 {
		t.Fatal(err, report, runs, builds)
	}
	for _, name := range []string{"expected-runs.json", "protocol.json", "report.json", "report.txt", "observations.jsonl"} {
		data, err := os.ReadFile(filepath.Join(root, "run", name))
		if err != nil {
			t.Fatal(name, err)
		}
		if name == "report.txt" {
			if string(data) != report.Text()+"\n" {
				t.Fatal("text report diverges from JSON")
			}
		} else if name == "observations.jsonl" {
			if bytes.Count(data, []byte("\n")) != 4 || !bytes.Contains(data, []byte(`"outcome":"errored"`)) {
				t.Fatal("missing failed observation")
			}
		} else if !json.Valid(data) {
			t.Fatal("invalid artifact", name)
		}
		if bytes.Contains(data, []byte("test-secret")) {
			t.Fatal("leaked credential")
		}
	}
	sessions, err := filepath.Glob(filepath.Join(root, "run", "*", "sessions", "*", "session.jsonl"))
	if err != nil || len(sessions) != 4 {
		t.Fatal("missing session files", err)
	}
	if err := d.build(t.Context()); err == nil {
		t.Fatal("existing directory reused")
	}
}
