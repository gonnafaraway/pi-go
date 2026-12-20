package telemetry

import (
	"cmp"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// TraceQuery filters by the first span's name and inclusive epoch millisecond
// bounds. All requested attributes must match a single span in the trace.
type TraceQuery struct {
	Name       string     `json:"name,omitempty"`
	Attributes Attributes `json:"attributes,omitempty"`
	Errors     bool       `json:"errors,omitempty"`
	StartMin   *float64   `json:"startMin,omitempty"`
	StartMax   *float64   `json:"startMax,omitempty"`
	Limit      int        `json:"limit,omitempty"`
	Cursor     string     `json:"cursor,omitempty"`
}

type TracePage struct {
	Traces []StoredTrace `json:"traces"`
	Cursor string        `json:"cursor,omitempty"`
}

type MetricQuery struct {
	Name       string     `json:"name"`
	Attributes Attributes `json:"attributes,omitempty"`
	StartMin   *float64   `json:"startMin,omitempty"`
	StartMax   *float64   `json:"startMax,omitempty"`
}

type position struct {
	start float64
	id    string
}

func parseCursor(raw string) (position, error) {
	if raw == "" {
		return position{}, nil
	}
	var parts []any
	if json.Unmarshal([]byte(raw), &parts) == nil && len(parts) == 2 {
		start, number := parts[0].(float64)
		id, str := parts[1].(string)
		if number && str && id != "" {
			return position{start, id}, nil
		}
	}
	return position{}, errors.New("invalid trace cursor")
}

func compare(a, b position) int {
	return cmp.Or(cmp.Compare(b.start, a.start), cmp.Compare(a.id, b.id))
}

func inRange(ms float64, low, high *float64) bool {
	return (low == nil || ms >= *low) && (high == nil || ms <= *high)
}

// Queries use JSON scalar equality, including numeric attributes that Go
// instrumentation recorded as integers and JSON callers supplied as floats.
func scalar(v any) any {
	switch v.(type) {
	case string, bool:
		return v
	}
	val := reflect.ValueOf(v)
	if val.IsValid() && val.CanConvert(reflect.TypeFor[float64]()) {
		return val.Convert(reflect.TypeFor[float64]()).Float()
	}
	return nil
}

func matches(actual, filter Attributes) bool {
	for k, want := range filter {
		v := scalar(want)
		if v == nil || v != scalar(actual[k]) {
			return false
		}
	}
	return true
}

// Recorded values are immutable. Take a slice header under the lock and
// perform filtering and detached snapshot construction outside it.
func (m *Memory) records() []Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.spans
}

func (m *Memory) GetTrace(id string) (StoredTrace, bool) {
	var records []Record
	for _, r := range m.records() {
		if r.Context[traceKey] == id {
			records = append(records, r)
		}
	}
	if len(records) == 0 {
		return StoredTrace{}, false
	}
	return storedTrace(id, records), true
}

type group struct {
	first  Record
	spans  []Record
	failed bool
	match  bool
}

func (g *group) add(r Record, q TraceQuery) {
	earlier := timestamp(r.Start) < timestamp(g.first.Start)
	tied := timestamp(r.Start) == timestamp(g.first.Start)
	if len(g.spans) == 0 || earlier || tied && carrierID(r.Context) < carrierID(g.first.Context) {
		g.first = r
	}
	g.spans = append(g.spans, r)
	g.failed = g.failed || r.Status == "error"
	g.match = g.match || matches(r.Attributes, q.Attributes)
}

func (m *Memory) FindTraces(q TraceQuery) (TracePage, error) {
	if q.Limit < 0 {
		return TracePage{}, errors.New("trace limit must be positive")
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	after, err := parseCursor(q.Cursor)
	if err != nil {
		return TracePage{}, err
	}
	groups := make(map[string]*group)
	for _, r := range m.records() {
		id := r.Context[traceKey]
		if groups[id] == nil {
			groups[id] = new(group)
		}
		groups[id].add(r, q)
	}
	var order []position
	for id, g := range groups {
		if !g.match || q.Errors && !g.failed || q.Name != "" && g.first.Name != q.Name {
			continue
		}
		p := position{timestamp(g.first.Start), id}
		if !inRange(p.start, q.StartMin, q.StartMax) || q.Cursor != "" && compare(p, after) <= 0 {
			continue
		}
		order = append(order, p)
	}
	slices.SortFunc(order, compare)
	page := TracePage{Traces: make([]StoredTrace, min(len(order), q.Limit))}
	for i := range page.Traces {
		id := order[i].id
		page.Traces[i] = storedTrace(id, groups[id].spans)
	}
	if len(order) > q.Limit {
		last := order[q.Limit-1]
		raw, err := json.Marshal([]any{last.start, last.id})
		if err != nil {
			return TracePage{}, err
		}
		page.Cursor = string(raw)
	}
	return page, nil
}

func (m *Memory) FindMetrics(q MetricQuery) []StoredMetric {
	m.mu.Lock()
	rows := m.metrics
	m.mu.Unlock()
	out := make([]StoredMetric, 0)
	for _, v := range rows {
		at := timestamp(v.At)
		if v.Name != q.Name || !inRange(at, q.StartMin, q.StartMax) || !matches(v.Attributes, q.Attributes) {
			continue
		}
		out = append(out, StoredMetric{
			IntervalMS: at, Name: v.Name, Kind: v.Kind, Unit: v.Unit, Attributes: clone(v.Attributes), Count: 1,
			Sum: v.Value, Min: v.Value, Max: v.Value,
		})
	}
	return out
}
