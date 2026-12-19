package llm

import (
	"context"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/telemetry"
)

func (c Client) Complete(
	ctx context.Context,
	history []agent.Message,
	tools []agent.Tool,
	delta func(string),
) (answer agent.Message, err error) {
	if delta == nil {
		delta = func(string) {}
	}
	if !telemetry.Enabled(ctx) {
		return c.complete(ctx, history, tools, delta)
	}
	attrs := telemetry.Attributes{"provider": c.Provider, "model": c.Model}
	opts := telemetry.Options{Name: "pi.ai.request", Attributes: attrs}
	err = telemetry.Trace(ctx, opts, func(child context.Context, span *telemetry.Span) error {
		start := time.Now()
		span.SetAttributes(telemetry.Attributes{"api": c.API, "reasoning": c.Thinking})
		first := true
		mark := func() {
			if !first {
				return
			}
			first = false
			span.AddEvent("pi.ai.first_chunk", nil)
			telemetry.Measure(
				child,
				"histogram",
				"pi.ai.first_chunk.duration",
				"ms",
				float64(time.Since(start))/1e6,
				attrs,
			)
		}
		var e error
		answer, e = c.complete(child, history, tools, func(text string) { mark(); delta(text) })
		stop := "stop"
		if e != nil {
			stop = "error"
		}
		for i, b := range answer.Content {
			mark()
			if b.Type == "toolCall" {
				stop = "toolUse"
			}
			span.AddEvent(
				"pi.ai.block",
				telemetry.Attributes{
					"index": i,
					"type":  b.Type,
					"size":  len(b.Text) + len(b.Arguments) + len(b.Thinking),
				},
			)
		}
		span.SetAttributes(telemetry.Attributes{"stop": stop})
		telemetry.Measure(
			child,
			"histogram",
			"pi.ai.request.duration",
			"ms",
			float64(time.Since(start))/1e6,
			telemetry.Attributes{"model": c.Model, "provider": c.Provider, "stop": stop},
		)
		if u := answer.Usage; u != nil {
			for _, v := range []struct {
				name string
				n    int
			}{{"input", u.Input}, {"output", u.Output}, {"cache_read", u.CacheRead}, {"cache_write", u.CacheWrite}} {
				telemetry.Measure(
					child,
					"counter",
					"pi.ai.tokens",
					"tokens",
					float64(v.n),
					telemetry.Attributes{"model": c.Model, "provider": c.Provider, "kind": v.name},
				)
			}
			if u.Cost != nil {
				telemetry.Measure(child, "counter", "pi.ai.cost", "USD", u.Cost.Total, attrs)
			}
		}
		return e
	})
	return answer, err
}
