// Package telemetry provides explicit, opt-in spans, propagation and measurements.
// Without an adapter, Trace invokes the callback once and records nothing.
package telemetry

import (
	"context"

	trace "github.com/gonnafaraway/pi-go/internal/api/integration/local/telemetry"
)

type (
	Memory       = trace.Memory
	TraceQuery   = trace.TraceQuery
	TracePage    = trace.TracePage
	MetricQuery  = trace.MetricQuery
	Store        = trace.Store
	StoredTrace  = trace.StoredTrace
	StoredSpan   = trace.StoredSpan
	StoredEvent  = trace.StoredEvent
	StoredLink   = trace.StoredLink
	SpanStatus   = trace.SpanStatus
	SpanError    = trace.SpanError
	StoredMetric = trace.StoredMetric
	Attributes   = trace.Attributes
	Carrier      = trace.Carrier
	Link         = trace.Link
	Event        = trace.Event
	Options      = trace.Options
	Record       = trace.Record
	Measurement  = trace.Measurement
	Adapter      = trace.Adapter
	Metrics      = trace.Metrics
	Span         = trace.Span
)

// RenderTrace displays a chronological forest. A missing parent makes a span
// a root. Attribute keys are sorted because Go maps lack insertion order.
func RenderTrace(spans []StoredSpan) string {
	return trace.RenderTrace(spans)
}

func WithAdapter(ctx context.Context, a Adapter) context.Context {
	return trace.WithAdapter(ctx, a)
}

func Enabled(ctx context.Context) bool {
	return trace.Enabled(ctx)
}

func Inject(ctx context.Context) Carrier {
	return trace.Inject(ctx)
}

func Extract(ctx context.Context, carrier Carrier) context.Context {
	return trace.Extract(ctx, carrier)
}

// Trace settles the span on return, error or panic. Error text is never copied automatically.
func Trace(ctx context.Context, opts Options, fn func(context.Context, *Span) error) (err error) {
	return trace.Trace(ctx, opts, fn)
}

func Measure(ctx context.Context, kind, name, unit string, value float64, a Attributes) {
	trace.Measure(ctx, kind, name, unit, value, a)
}
