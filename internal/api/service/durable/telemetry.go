package durable

import (
	"context"
	"errors"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/telemetry"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/workflow"
)

type phaseSpanKey struct{}

func report(ctx context.Context, kind string) {
	attrs := telemetry.Attributes{"type": kind}
	telemetry.Measure(ctx, "counter", "pi.durable.reports", "", 1, attrs)
	if span, ok := ctx.Value(phaseSpanKey{}).(*telemetry.Span); ok {
		span.AddEvent("pi.durable.report", attrs)
	}
}

func checkpointEvent(ctx context.Context, name string) {
	if span, ok := ctx.Value(phaseSpanKey{}).(*telemetry.Span); ok {
		span.AddEvent("pi.durable.checkpoint", telemetry.Attributes{"phase": name})
	}
}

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
	name, kind := s.Phase, "run"
	if s.Task != nil {
		name = s.Task.Phase
	}
	if s.Aborting {
		kind = "abort"
	}
	attrs := telemetry.Attributes{
		"task.id": s.Active[0], "task.name": task, "kind": kind, "phase": name,
		"attempt": s.Attempts, "resumed": s.Attempts > 1,
	}
	if len(s.Pending) > 0 {
		attrs["tool.name"], attrs["tool.call_id"] = s.Pending[0].Name, s.Pending[0].ID
	}
	var suspended error
	err = telemetry.Trace(parent, telemetry.Options{Name: "pi.durable.phase", Attributes: attrs},
		func(child context.Context, span *telemetry.Span) error {
			child = context.WithValue(child, phaseSpanKey{}, span)
			start := time.Now()
			live := telemetry.Attributes{"task": task}
			telemetry.Measure(child, "upDownCounter", "pi.durable.tasks.active", "", 1, live)
			defer telemetry.Measure(child, "upDownCounter", "pi.durable.tasks.active", "", -1, live)
			var runErr error
			value, runErr = run(child)
			outcome := "done"
			switch {
			case errors.Is(runErr, ErrSuspended):
				outcome = "sleeping"
				suspended, runErr = runErr, nil
			case errors.Is(runErr, context.Canceled):
				outcome = "aborted"
				span.SetStatus("ok", "")
			case runErr != nil:
				outcome = "faulted"
				span.SetStatus("error", "task_faulted")
				report(child, "task_error")
			case s.Aborting:
				outcome = "aborted"
			default:
				if step, ok := any(value).(workflow.TaskStep); ok && step.Next != "" {
					outcome = "next=" + step.Next
				}
			}
			span.SetAttributes(telemetry.Attributes{"outcome": outcome})
			telemetry.Measure(child, "histogram", "pi.durable.phase.duration", "ms",
				float64(time.Since(start))/1e6,
				telemetry.Attributes{"task": task, "phase": name, "outcome": outcome})
			return runErr
		})
	if suspended != nil {
		return value, suspended
	}
	return value, err
}
