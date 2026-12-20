package telemetry

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTraceQueries(t *testing.T) {
	var m Memory
	add := func(trace, id string, start int64, name, status string, a Attributes) {
		m.Record(Record{
			Context: Carrier{traceKey: trace, scopeKey: "local", spanKey: id}, Name: name, Status: status,
			Start: time.UnixMilli(start), End: time.UnixMilli(start + 1), Attributes: a,
		})
	}
	add("a", "2", 11, "read", "error", Attributes{"model": "test", "tokens": 5})
	add("a", "1", 10, "agent", "ok", Attributes{"region": "us"})
	add("b", "3", 10, "agent", "ok", nil)
	add("c", "4", 9, "early", "ok", nil)
	add("d", "5", 13, "late", "ok", nil)
	var store Store = &m
	exact := 10.0
	q := TraceQuery{
		Name:       "agent",
		Errors:     true,
		StartMin:   &exact,
		StartMax:   &exact,
		Attributes: Attributes{"tokens": 5.0, "model": "test"},
	}
	p, err := store.FindTraces(q)
	if err != nil || len(p.Traces) != 1 || p.Traces[0].TraceID != "a" || p.Traces[0].Spans[0].ID != "local:1" {
		t.Fatal(p, err)
	}
	p.Traces[0].Spans[1].Attributes["tokens"] = 0
	got, ok := store.GetTrace("a")
	if !ok || got.Spans[1].Attributes["tokens"] != 5 {
		t.Fatal("query leaked stored values")
	}
	if _, ok = store.GetTrace("missing"); ok {
		t.Fatal("unknown trace")
	}
	q.Attributes["region"] = "us"
	if p, err = store.FindTraces(q); err != nil || len(p.Traces) != 0 {
		t.Fatal("combined attributes across spans")
	}
	q = TraceQuery{Limit: 2}
	if p, err = store.FindTraces(
		q,
	); err != nil || len(p.Traces) != 2 || p.Cursor != `[10,"a"]` ||
		p.Traces[0].TraceID != "d" {
		t.Fatal(p, err)
	}
	q.Cursor = p.Cursor
	if p, err = store.FindTraces(
		q,
	); err != nil || len(p.Traces) != 2 || p.Cursor != "" || p.Traces[0].TraceID != "b" ||
		p.Traces[1].TraceID != "c" {
		t.Fatal(p, err)
	}
	for _, invalid := range []TraceQuery{{Limit: -1}, {Cursor: "bad"}, {Cursor: `[null,"1"]`}, {Cursor: `[3,4]`}} {
		if _, err := store.FindTraces(invalid); err == nil {
			t.Error("accepted invalid request", invalid)
		}
	}
}

func TestMetricQueries(t *testing.T) {
	var m Memory
	for i := range 4 {
		m.Measure(
			Measurement{
				Name:       "input",
				Kind:       "histogram",
				At:         time.UnixMilli(int64(i)),
				Unit:       "tokens",
				Value:      float64(i),
				Attributes: Attributes{"cached": i%2 == 0},
			},
		)
	}
	low, high := 1.0, 2.0
	q := MetricQuery{Name: "input", StartMin: &low, StartMax: &high, Attributes: Attributes{"cached": true}}
	rows := m.FindMetrics(q)
	if len(rows) != 1 || rows[0].Count != 1 || rows[0].Min != 2 || rows[0].Max != 2 || rows[0].Sum != 2 ||
		rows[0].Unit != "tokens" {
		t.Fatal(rows)
	}
	rows[0].Attributes["cached"] = false
	if len(m.FindMetrics(q)) != 1 {
		t.Fatal("metric leaked stored attributes")
	}
}

// trace.txt was rendered by packages/telemetry/src/render.ts at b26feb7.
func TestRenderUpstreamTrace(t *testing.T) {
	raw, err := os.ReadFile("testdata/trace.json")
	if err != nil {
		t.Fatal(err)
	}
	var spans []StoredSpan
	if err = json.Unmarshal(raw, &spans); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/trace.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := RenderTrace(spans); got != strings.TrimSuffix(strings.ReplaceAll(string(want), "\r\n", "\n"), "\n") {
		t.Fatal(got)
	}
	if got := RenderTrace(nil); got != "" {
		t.Error(got)
	}
}
