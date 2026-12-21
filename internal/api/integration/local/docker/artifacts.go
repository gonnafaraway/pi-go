package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/evals"
)

type protocol struct {
	SchemaVersion  int              `json:"schemaVersion"`
	Model          string           `json:"model"`
	RunsPerVariant int              `json:"runsPerVariant"`
	Images         map[string]Image `json:"images"`
	Files          []string         `json:"files"`
	Cases          []caseFile       `json:"cases"`
	Tasks          []evals.Task     `json:"tasks"`
	Digest         string           `json:"protocolDigest,omitempty"`
}

type caseFile struct {
	EvalSet string `json:"evalSet"`
	CaseID  string `json:"caseId"`
	File    string `json:"file"`
}

func (d *Docker) save(name string, data any) error {
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d.options.Artifacts, name), append(raw, '\n'), 0o600)
}

// Evaluate runs both variants and keeps successful and failed observations.
// The append-only observations file survives interruptions between tasks.
func (d *Docker) Evaluate(ctx context.Context, files []string, pattern string) (evals.Report, error) {
	tasks, err := d.Plan(ctx, files, pattern)
	if err != nil {
		return evals.Report{}, err
	}
	p := protocol{
		SchemaVersion: 1, Model: tasks[0].Model, RunsPerVariant: d.options.Repeats,
		Images: d.images, Files: append([]string{}, files...), Tasks: tasks,
	}
	for i := 0; i < len(tasks); i += 2 * d.options.Repeats {
		t := tasks[i]
		p.Cases = append(p.Cases, caseFile{t.EvalSet, t.CaseID, t.File})
	}
	data, err := json.Marshal(p)
	if err != nil {
		return evals.Report{}, err
	}
	hash := sha256.Sum256(data)
	p.Digest = hex.EncodeToString(hash[:])
	if err = d.save("protocol.json", p); err != nil {
		return evals.Report{}, err
	}
	if err = d.save("expected-runs.json", tasks); err != nil {
		return evals.Report{}, err
	}
	log, err := os.OpenFile(
		filepath.Join(d.options.Artifacts, "observations.jsonl"),
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		0o600,
	)
	if err != nil {
		return evals.Report{}, err
	}
	defer func() { _ = log.Close() }()
	enc := json.NewEncoder(log)
	all := make([]evals.Observation, 0, len(tasks))
	var failures []error
	for _, task := range tasks {
		if err = ctx.Err(); err != nil {
			return evals.Report{}, err
		}
		rows, runErr := evals.Execute(ctx, []evals.Task{task}, d.Run)
		if len(rows) == 0 {
			return evals.Report{}, runErr
		}
		if runErr != nil {
			failures = append(failures, runErr)
		}
		if err = enc.Encode(rows[0]); err != nil {
			return evals.Report{}, err
		}
		if err = log.Sync(); err != nil {
			return evals.Report{}, err
		}
		all = append(all, rows[0])
	}
	report, err := evals.Summarize(p.Digest, tasks, all)
	if err != nil {
		return evals.Report{}, err
	}
	jsonErr := d.save("report.json", report)
	textErr := os.WriteFile(filepath.Join(d.options.Artifacts, "report.txt"), []byte(report.Text()+"\n"), 0o600)
	return report, errors.Join(jsonErr, textErr, errors.Join(failures...))
}
