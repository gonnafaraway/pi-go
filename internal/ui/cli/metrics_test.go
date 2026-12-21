package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

func TestTaskVerificationAndReport(t *testing.T) {
	file := filepath.Join(t.TempDir(), "results.jsonl")
	exit := 0
	o := Input{
		MetricsFile:   file,
		TaskID:        "case1",
		VerifyCommand: "test",
		Shell: func(context.Context, string) (agent.ShellResult, error) {
			return agent.ShellResult{ExitCode: &exit}, nil
		},
	}
	for i := range 2 {
		exit = i
		err := o.task(t.Context(), func(agent.Event) {}, func(_ context.Context, emit func(agent.Event)) error {
			emit(agent.Event{Type: "message_update", Delta: "secret"})
			return nil
		})
		if (err == nil) != (i == 0) {
			t.Fatal(i, err)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte("secret")) {
		t.Fatal(err, string(data))
	}
	var out bytes.Buffer
	if err := Metrics(
		[]string{"--k", "2", file},
		&out,
		io.Discard,
	); err != nil || !strings.Contains(out.String(), `"taskSuccessRate":0.5`) ||
		!strings.Contains(out.String(), `"passPowerK":0`) {
		t.Fatal(out.String(), err)
	}
}
