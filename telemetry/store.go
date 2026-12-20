package telemetry

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Store is the read-only view of completed traces and measurements.
type Store interface {
	GetTrace(id string) (StoredTrace, bool)
	FindTraces(query TraceQuery) (TracePage, error)
	FindMetrics(query MetricQuery) []StoredMetric
}

type StoredTrace struct {
	TraceID string       `json:"traceId"`
	Spans   []StoredSpan `json:"spans"`
}

type StoredSpan struct {
	ID         string        `json:"id"`
	TraceID    string        `json:"traceId"`
	ParentID   string        `json:"parentId,omitempty"`
	Name       string        `json:"name"`
	StartedMS  float64       `json:"startedMs"`
	EndedMS    float64       `json:"endedMs"`
	Attributes Attributes    `json:"attributes"`
	Events     []StoredEvent `json:"events"`
	Links      []StoredLink  `json:"links"`
	Status     SpanStatus    `json:"status"`
}

type StoredEvent struct {
	Name       string     `json:"name"`
	TimeMS     float64    `json:"timeMs"`
	Attributes Attributes `json:"attributes"`
}

type StoredLink struct {
	TraceID    string     `json:"traceId"`
	SpanID     string     `json:"spanId"`
	Attributes Attributes `json:"attributes,omitempty"`
}

type SpanStatus struct {
	Status string     `json:"status"`
	Error  *SpanError `json:"error,omitempty"`
}

type SpanError struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

type StoredMetric struct {
	IntervalMS float64    `json:"intervalMs"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Unit       string     `json:"unit,omitempty"`
	Attributes Attributes `json:"attributes"`
	Count      int        `json:"count"`
	Sum        float64    `json:"sum"`
	Min        float64    `json:"min"`
	Max        float64    `json:"max"`
}

func carrierID(c Carrier) string {
	if c[scopeKey] == "" || c[spanKey] == "" {
		return ""
	}
	return c[scopeKey] + ":" + c[spanKey]
}

func timestamp(t time.Time) float64 {
	return float64(t.Round(time.Microsecond).UnixMicro()) / 1000
}

func milliseconds(ms float64) float64 { return math.Round(ms*1000) / 1000 }

func storedSpan(r Record) StoredSpan {
	s := StoredSpan{
		ID: carrierID(r.Context), TraceID: r.Context[traceKey], ParentID: carrierID(r.Parent),
		Name: r.Name, StartedMS: timestamp(r.Start), EndedMS: timestamp(r.End),
		Attributes: clone(r.Attributes), Status: SpanStatus{Status: r.Status},
		Events: make([]StoredEvent, len(r.Events)), Links: make([]StoredLink, len(r.Links)),
	}
	if r.Status == "error" && r.ErrorName != "" {
		s.Status.Error = &SpanError{Name: r.ErrorName}
	}
	for i, e := range r.Events {
		s.Events[i] = StoredEvent{
			Name:       e.Name,
			TimeMS:     milliseconds(float64(e.At.Sub(r.Start)) / float64(time.Millisecond)),
			Attributes: clone(e.Attributes),
		}
	}
	for i, l := range r.Links {
		s.Links[i] = StoredLink{
			TraceID:    l.Context[traceKey],
			SpanID:     carrierID(l.Context),
			Attributes: clone(l.Attributes),
		}
	}
	return s
}

func storedTrace(id string, records []Record) StoredTrace {
	spans := make([]StoredSpan, len(records))
	for i, r := range records {
		spans[i] = storedSpan(r)
	}
	slices.SortFunc(spans, func(a, b StoredSpan) int {
		return cmp.Or(cmp.Compare(a.StartedMS, b.StartedMS), cmp.Compare(a.ID, b.ID))
	})
	return StoredTrace{TraceID: id, Spans: spans}
}
