// Package evals plans and compares paired coding-agent evaluations.
package evals

import (
	"context"
	"io"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/docker"
	evaluation "github.com/gonnafaraway/pi-go/internal/api/usecase/evals"
)

type (
	DockerOptions = docker.DockerOptions
	Image         = docker.Image
	Docker        = docker.Docker
	Case          = evaluation.Case
	Identity      = evaluation.Identity
	Run           = evaluation.Run
	Task          = evaluation.Task
	Runner        = evaluation.Runner
	Result        = evaluation.Result
	Observation   = evaluation.Observation
	Summary       = evaluation.Summary
	Comparison    = evaluation.Comparison
	Total         = evaluation.Total
	Totals        = evaluation.Totals
	Blocked       = evaluation.Blocked
	Report        = evaluation.Report
)

const (
	Control   = evaluation.Control
	Treatment = evaluation.Treatment
)

// BuildDocker builds and pins both upstream images by immutable ID.
func BuildDocker(ctx context.Context, o DockerOptions) (*Docker, error) {
	return docker.BuildDocker(ctx, o)
}

func Discover(data []byte) ([]Case, error) {
	return evaluation.Discover(data)
}

func Plan(cases []Case, model string, repeats int) ([]Task, error) {
	return evaluation.Plan(cases, model, repeats)
}

// Execute records failed runs without dropping the rest of the planned cohort.
func Execute(ctx context.Context, tasks []Task, run Runner) ([]Observation, error) {
	return evaluation.Execute(ctx, tasks, run)
}

func Summarize(digest string, tasks []Task, observations []Observation) (Report, error) {
	return evaluation.Summarize(digest, tasks, observations)
}

// ReadVitest checks that exactly one assertion belongs to the task. Test
// failures retain their measured cost. Missing or ambiguous reports are errors.
func ReadVitest(task Task, input io.Reader, artifacts string) (Result, error) {
	return docker.ReadVitest(task, input, artifacts)
}
