package telemetry_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gonnafaraway/pi-go/sdk/telemetry"
)

func TestPropagationAndSettlement(t *testing.T) {
	a, b := new(telemetry.Memory), new(telemetry.Memory)
	parent := telemetry.WithAdapter(t.Context(), a)
	var saved *telemetry.Span
	var carrier telemetry.Carrier
	failure := errors.New("private error text")
	err := telemetry.Trace(
		parent,
		telemetry.Options{Name: "client"},
		func(child context.Context, span *telemetry.Span) error {
			saved = span
			span.SetStatus("ok", "")
			span.SetStatus("error", "test")
			span.SetAttributes(telemetry.Attributes{"color": "blue"})
			span.SetAttributes(telemetry.Attributes{"color": nil})
			carrier = telemetry.Inject(child)
			other := telemetry.Extract(telemetry.WithAdapter(t.Context(), b), carrier)
			return telemetry.Trace(
				other,
				telemetry.Options{Name: "server", Links: []telemetry.Link{{Context: carrier}}},
				func(ctx context.Context, s *telemetry.Span) error {
					s.AddEvent("hit", nil)
					telemetry.Measure(ctx, "histogram", "duration", "ms", 4, nil)
					return failure
				},
			)
		},
	)
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	saved.AddEvent("late", nil)
	saved.SetStatus("ok", "")
	carrier["pi-memory-trace"] = "corrupt"
	client, server := a.Spans()[0], b.Spans()[0]
	if len(client.Events) != 0 || client.Status != "error" || client.ErrorName != "test" ||
		client.Attributes["color"] != "blue" ||
		server.Status != "error" ||
		len(server.Links) != 1 ||
		server.Parent["pi-memory-trace"] != client.Context["pi-memory-trace"] ||
		len(b.Measurements("duration")) != 1 {
		t.Fatal(client, server)
	}
	server.Events[0].Name = "changed"
	if b.Spans()[0].Events[0].Name != "hit" {
		t.Fatal("snapshot mutation escaped")
	}
}

func TestNoopAndPanic(t *testing.T) {
	count := 0
	if err := telemetry.Trace(t.Context(), telemetry.Options{}, func(ctx context.Context, s *telemetry.Span) error {
		count++
		s.AddEvent("unused", nil)
		if telemetry.Inject(ctx) != nil {
			t.Fatal("no-op carrier")
		}
		return nil
	}); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	memory := new(telemetry.Memory)
	defer func() {
		if recover() != "boom" || memory.Spans()[0].Status != "error" {
			t.Fatal("panic settlement")
		}
	}()
	_ = telemetry.Trace(
		telemetry.WithAdapter(t.Context(), memory),
		telemetry.Options{Name: "panic"},
		func(context.Context, *telemetry.Span) error { panic("boom") },
	)
}
