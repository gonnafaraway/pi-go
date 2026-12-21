package telemetry

import (
	"crypto/rand"
	"maps"
	"slices"
	"strconv"
	"sync"
)

// Memory is a zero-value usable, concurrency-safe recorder. Snapshots are detached.
type Memory struct {
	mu      sync.Mutex
	scope   string
	next    uint64
	spans   []Record
	metrics []Measurement
}

const (
	scopeKey = "pi-memory-scope"
	spanKey  = "pi-memory-span"
	traceKey = "pi-memory-trace"
)

func (m *Memory) Child(parent Carrier) Carrier {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.scope == "" {
		m.scope = rand.Text()
	}
	m.next++
	trace := parent[traceKey]
	if trace == "" {
		trace = rand.Text()
	}
	return Carrier{traceKey: trace, scopeKey: m.scope, spanKey: strconv.FormatUint(m.next, 10)}
}

func (m *Memory) Extract(input Carrier) Carrier {
	if input[traceKey] == "" || input[scopeKey] == "" || input[spanKey] == "" {
		return nil
	}
	return Carrier{traceKey: input[traceKey], scopeKey: input[scopeKey], spanKey: input[spanKey]}
}

func snapshot(r Record) Record {
	r.Context = maps.Clone(r.Context)
	r.Parent = maps.Clone(r.Parent)
	r.Attributes = clone(r.Attributes)
	r.Events = slices.Clone(r.Events)
	for i, e := range r.Events {
		r.Events[i].Attributes = clone(e.Attributes)
	}
	r.Links = slices.Clone(r.Links)
	for i, l := range r.Links {
		r.Links[i] = Link{maps.Clone(l.Context), clone(l.Attributes)}
	}
	return r
}

func metric(v Measurement) Measurement {
	v.Attributes = clone(v.Attributes)
	v.Context = maps.Clone(v.Context)
	return v
}

func (m *Memory) Record(v Record) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.spans = append(m.spans, snapshot(v))
}

func (m *Memory) Measure(v Measurement) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.metrics = append(m.metrics, metric(v))
}
func (m *Memory) Spans() []Record { return m.Trace("") }
func (m *Memory) Trace(id string) []Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []Record
	for _, v := range m.spans {
		if id == "" || v.Context[traceKey] == id {
			result = append(result, snapshot(v))
		}
	}
	return result
}

func (m *Memory) Measurements(name string) []Measurement {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []Measurement
	for _, v := range m.metrics {
		if name == "" || v.Name == name {
			result = append(result, metric(v))
		}
	}
	return result
}
func (m *Memory) Clear() { m.mu.Lock(); defer m.mu.Unlock(); m.spans = nil; m.metrics = nil }
