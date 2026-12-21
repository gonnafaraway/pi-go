// Package metrics exposes opt-in task measurements and evaluation.
package metrics

import (
	"context"
	"io"

	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

type (
	Task    = metrics.Task
	Report  = metrics.Report
	Summary = metrics.Summary
)

func Start(ctx context.Context, id string, expected []string) (context.Context, *Task) {
	return metrics.Start(ctx, id, expected)
}
func Summarize(in io.Reader, k int) (Summary, error) { return metrics.Summarize(in, k) }
