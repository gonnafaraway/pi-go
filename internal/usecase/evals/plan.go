// Package evals plans and compares paired coding-agent evaluations.
package evals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	Control   = "without_docs"
	Treatment = "with_docs"
)

type Case struct {
	File     string `json:"file"`
	FullName string `json:"fullName"`
	EvalSet  string `json:"evalSet"`
	CaseID   string `json:"caseId"`
}
type Identity struct {
	EvalSet   string `json:"evalSet"`
	CaseID    string `json:"caseId"`
	Model     string `json:"model"`
	RunNumber int    `json:"runNumber"`
}
type Run struct {
	Identity
	Variant string `json:"variant"`
}
type Task struct {
	Run
	File     string `json:"file"`
	FullName string `json:"fullName"`
}

func Discover(data []byte) ([]Case, error) {
	var rows []struct{ Name, File *string }
	if err := json.Unmarshal(data, &rows); err != nil || rows == nil {
		return nil, errors.New("expected discovered cases array")
	}
	seen := map[string]bool{}
	cases := make([]Case, 0, len(rows))
	for _, r := range rows {
		if r.Name == nil || r.File == nil {
			return nil, errors.New("expected case name and file")
		}
		parts := strings.Split(*r.Name, " > ")
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" || seen[*r.Name] {
			return nil, fmt.Errorf("invalid or duplicate case %q", *r.Name)
		}
		seen[*r.Name] = true
		cases = append(cases, Case{*r.File, *r.Name, parts[0], parts[1]})
	}
	return cases, nil
}

func Plan(cases []Case, model string, repeats int) ([]Task, error) {
	if !strings.Contains(model, "/") || strings.HasPrefix(model, "/") || strings.HasSuffix(model, "/") {
		return nil, errors.New("expected provider/model")
	}
	if repeats < 1 || int64(repeats) > 9007199254740991 {
		return nil, errors.New("invalid number of repetitions")
	}
	tasks := []Task{}
	for _, c := range cases {
		for i := range repeats {
			variants := [2]string{Control, Treatment}
			if i%2 == 1 {
				variants[0], variants[1] = variants[1], variants[0]
			}
			for _, v := range variants {
				tasks = append(tasks, Task{Run{Identity{c.EvalSet, c.CaseID, model, i + 1}, v}, c.File, c.FullName})
			}
		}
	}
	return tasks, nil
}

type Runner func(context.Context, Task) (Result, error)

// Execute records failed runs without dropping the rest of the planned cohort.
func Execute(ctx context.Context, tasks []Task, run Runner) ([]Observation, error) {
	observations := make([]Observation, 0, len(tasks))
	var failures []error
	for _, task := range tasks {
		if ctx.Err() != nil {
			break
		}
		result, err := run(ctx, task)
		if err == nil {
			err = result.Validate()
		}
		if err != nil {
			failures = append(
				failures,
				fmt.Errorf("%s %s run %d: %w", task.FullName, task.Variant, task.RunNumber, err),
			)
			result = Result{Outcome: "errored"}
		}
		observations = append(observations, Observation{task.Run, result})
	}
	return observations, errors.Join(append(failures, ctx.Err())...)
}
