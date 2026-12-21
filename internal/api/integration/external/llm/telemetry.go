package llm

import (
	"context"
	"errors"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/telemetry"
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
	start := telemetry.Attributes{"provider": c.Provider, "model": c.Model}
	if c.Thinking != "" {
		start["reasoning"] = c.Thinking
	}
	err = telemetry.Trace(
		ctx,
		telemetry.Options{Name: "pi.ai.request", Attributes: start},
		func(child context.Context, span *telemetry.Span) error {
			trace := requestTrace{
				ctx: child, span: span, start: time.Now(), provider: c.Provider, model: c.Model,
			}
			if c.updates == nil {
				c.updates = c.newUpdates(trace.observe)
			} else {
				emit := c.updates.emit
				c.updates.emit = func(event agent.Update) { trace.observe(event); emit(event) }
			}
			var requestErr error
			answer, requestErr = c.complete(child, history, tools, delta)
			trace.finish(answer, c.updates.partial.API, requestErr)
			return requestErr
		},
	)
	return answer, err
}

type requestTrace struct {
	ctx             context.Context
	span            *telemetry.Span
	start           time.Time
	provider, model string
	firstSeen       bool
	toolChars       map[int]int
}

func (r *requestTrace) attributes() telemetry.Attributes {
	return telemetry.Attributes{"provider": r.provider, "model": r.model}
}

func (r *requestTrace) observe(e agent.Update) {
	if !r.firstSeen {
		r.firstSeen = true
		r.span.AddEvent("pi.ai.first_chunk", nil)
		telemetry.Measure(
			r.ctx,
			"histogram",
			"pi.ai.first_chunk.duration",
			"ms",
			float64(time.Since(r.start))/1e6,
			r.attributes(),
		)
	}
	switch e.Type {
	case "toolcall_delta":
		if r.toolChars == nil {
			r.toolChars = make(map[int]int)
		}
		r.toolChars[e.ContentIndex] += agent.UTF16Len(e.Delta)
	case "toolcall_end":
		if e.ToolCall != nil {
			r.span.AddEvent("pi.ai.block", telemetry.Attributes{
				"type":  "tool_call",
				"index": e.ContentIndex,
				"tool":  e.ToolCall.Name,
				"chars": r.toolChars[e.ContentIndex],
			})
		}
		delete(r.toolChars, e.ContentIndex)
	case "text_end", "thinking_end":
		kind := "text"
		if e.Type == "thinking_end" {
			kind = "thinking"
		}
		r.span.AddEvent(
			"pi.ai.block",
			telemetry.Attributes{"type": kind, "index": e.ContentIndex, "chars": agent.UTF16Len(e.Content)},
		)
	}
}

func stopReason(m agent.Message, err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "aborted"
	case err != nil:
		return "error"
	case m.StopReason != "":
		return m.StopReason
	}
	for _, b := range m.Content {
		if b.Type == "toolCall" {
			return "toolUse"
		}
	}
	return "stop"
}

func (r *requestTrace) finish(m agent.Message, api string, err error) {
	stop := stopReason(m, err)
	switch stop {
	case "aborted":
		r.span.SetStatus("ok", "")
	case "error":
		r.span.SetStatus("error", "provider_error")
	}
	end := telemetry.Attributes{"stop": stop, "api": api}
	if m.ResponseID != "" {
		end["response.id"] = m.ResponseID
	}
	attrs := r.attributes()
	attrs["stop"] = stop
	telemetry.Measure(r.ctx, "histogram", "pi.ai.request.duration", "ms", float64(time.Since(r.start))/1e6, attrs)
	if u := m.Usage; u != nil {
		for _, v := range []struct {
			name string
			n    int
		}{
			{"input", u.Input}, {"output", u.Output}, {"cache_read", u.CacheRead}, {"cache_write", u.CacheWrite},
		} {
			end["usage."+v.name] = v.n
			tokenAttrs := r.attributes()
			tokenAttrs["kind"] = v.name
			telemetry.Measure(r.ctx, "counter", "pi.ai.tokens", "token", float64(v.n), tokenAttrs)
		}
		if u.Cost != nil {
			end["cost.total"] = u.Cost.Total
			telemetry.Measure(r.ctx, "counter", "pi.ai.cost", "USD", u.Cost.Total, r.attributes())
		}
	}
	r.span.SetAttributes(end)
}
