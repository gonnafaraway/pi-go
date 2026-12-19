package durable

import (
	"context"
	"time"

	"github.com/gonnafaraway/pi-go/telemetry"
)

func phase[T any](
	ctx context.Context,
	s *checkpoint,
	task string,
	run func(context.Context) (T, error),
) (value T, err error) {
	if !telemetry.Enabled(ctx) {
		return run(ctx)
	}
	parent := telemetry.Extract(ctx, s.Trace)
	err = telemetry.Trace(
		parent,
		telemetry.Options{
			Name:       "pi.durable.phase",
			Attributes: telemetry.Attributes{"task": task, "phase": s.Phase, "resumed": s.Attempts > 1},
		},
		func(child context.Context, span *telemetry.Span) error {
			start := time.Now()
			attrs := telemetry.Attributes{"task": task}
			telemetry.Measure(child, "upDownCounter", "pi.durable.tasks.active", "tasks", 1, attrs)
			defer telemetry.Measure(child, "upDownCounter", "pi.durable.tasks.active", "tasks", -1, attrs)
			if s.Attempts > 1 {
				span.AddEvent("pi.durable.replay", telemetry.Attributes{"attempt": s.Attempts})
			}
			var runErr error
			value, runErr = run(child)
			outcome := "ok"
			if runErr != nil {
				outcome = "error"
			}
			telemetry.Measure(
				child,
				"histogram",
				"pi.durable.phase.duration",
				"ms",
				float64(time.Since(start))/1e6,
				telemetry.Attributes{"task": task, "phase": s.Phase, "outcome": outcome},
			)
			return runErr
		},
	)
	return value, err
}
