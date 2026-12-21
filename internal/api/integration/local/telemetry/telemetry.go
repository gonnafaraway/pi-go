// Package telemetry provides explicit, opt-in spans, propagation and measurements.
// Without an adapter, Trace invokes the callback once and records nothing.
package telemetry

import (
	"context"
	"maps"
	"math"
	"slices"
	"sync"
	"time"
)

type (
	Attributes map[string]any
	Carrier    map[string]string
	Link       struct {
		Context    Carrier    `json:"context"`
		Attributes Attributes `json:"attributes,omitempty"`
	}
)

type Event struct {
	Name       string     `json:"name"`
	Attributes Attributes `json:"attributes,omitempty"`
	At         time.Time  `json:"at"`
}
type Options struct {
	Name       string
	Attributes Attributes
	Links      []Link
}
type Record struct {
	Name       string     `json:"name"`
	Context    Carrier    `json:"context"`
	Parent     Carrier    `json:"parentContext,omitempty"`
	Attributes Attributes `json:"attributes"`
	Events     []Event    `json:"events,omitempty"`
	Links      []Link     `json:"links,omitempty"`
	Status     string     `json:"status"`
	ErrorName  string     `json:"errorName,omitempty"`
	Start      time.Time  `json:"start"`
	End        time.Time  `json:"end"`
}
type Measurement struct {
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	Unit       string     `json:"unit,omitempty"`
	Value      float64    `json:"value"`
	Attributes Attributes `json:"attributes,omitempty"`
	Context    Carrier    `json:"context,omitempty"`
	At         time.Time  `json:"at"`
}

// Adapter owns its opaque carrier format. Implementations must support concurrent calls.
type Adapter interface {
	Child(Carrier) Carrier
	Extract(Carrier) Carrier
	Record(Record)
}
type (
	Metrics interface{ Measure(Measurement) }
	key     struct{}
	scope   struct {
		adapter Adapter
		parent  Carrier
	}
)

func WithAdapter(ctx context.Context, a Adapter) context.Context {
	return context.WithValue(ctx, key{}, scope{adapter: a})
}
func current(ctx context.Context) scope  { v, _ := ctx.Value(key{}).(scope); return v }
func Enabled(ctx context.Context) bool   { return current(ctx).adapter != nil }
func Inject(ctx context.Context) Carrier { return maps.Clone(current(ctx).parent) }
func Extract(ctx context.Context, carrier Carrier) context.Context {
	root := current(ctx)
	if root.adapter == nil {
		return ctx
	}
	root.parent = maps.Clone(root.adapter.Extract(maps.Clone(carrier)))
	return context.WithValue(ctx, key{}, root)
}

type Span struct {
	mu      sync.Mutex
	record  *Record
	adapter Adapter
}

func clone(a Attributes) Attributes {
	result := make(Attributes, len(a))
	for k, v := range a {
		switch x := v.(type) {
		case nil:
			continue
		case []string:
			result[k] = slices.Clone(x)
		case []float64:
			result[k] = slices.Clone(x)
		case []int:
			result[k] = slices.Clone(x)
		case []bool:
			result[k] = slices.Clone(x)
		case Attributes:
			result[k] = clone(x)
		case map[string]any:
			result[k] = clone(x)
		case string, bool, float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			result[k] = x
		}
	}
	return result
}

func (s *Span) SetAttributes(a Attributes) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.record != nil {
		maps.Copy(s.record.Attributes, clone(a))
	}
}

func (s *Span) SetStatus(status, errorName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.record != nil && (status == "ok" || status == "error") {
		s.record.Status = status
		s.record.ErrorName = errorName
	}
}

func (s *Span) AddEvent(name string, a Attributes) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.record != nil {
		s.record.Events = append(s.record.Events, Event{name, clone(a), time.Now()})
	}
}

func (s *Span) AddLink(link Link) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.record == nil || len(link.Context) == 0 {
		return
	}
	target := s.adapter.Extract(maps.Clone(link.Context))
	if len(target) > 0 {
		s.record.Links = append(s.record.Links, Link{maps.Clone(target), clone(link.Attributes)})
	}
}

func (s *Span) finish(failed bool) {
	s.mu.Lock()
	r := s.record
	s.record = nil
	s.mu.Unlock()
	if r.Status == "" {
		r.Status = "ok"
		if failed {
			r.Status = "error"
		}
	}
	r.End = time.Now()
	s.adapter.Record(*r)
}

// Trace settles the span on return, error or panic. Error text is never copied automatically.
func Trace(ctx context.Context, opts Options, fn func(context.Context, *Span) error) (err error) {
	parent := current(ctx)
	if parent.adapter == nil {
		return fn(ctx, &Span{})
	}
	id := parent.adapter.Child(maps.Clone(parent.parent))
	s := &Span{
		adapter: parent.adapter,
		record: &Record{
			Name:       opts.Name,
			Start:      time.Now(),
			Context:    maps.Clone(id),
			Parent:     maps.Clone(parent.parent),
			Attributes: clone(opts.Attributes),
		},
	}
	for _, link := range opts.Links {
		s.AddLink(link)
	}
	child := context.WithValue(ctx, key{}, scope{parent.adapter, maps.Clone(id)})
	returned := false
	defer func() { s.finish(!returned || err != nil) }()
	err = fn(child, s)
	returned = true
	return err
}

func Measure(ctx context.Context, kind, name, unit string, value float64, a Attributes) {
	v := current(ctx)
	sink, ok := v.adapter.(Metrics)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	switch kind {
	case "counter":
		if value < 0 {
			return
		}
	case "upDownCounter", "histogram":
	default:
		return
	}
	sink.Measure(
		Measurement{
			Kind:       kind,
			Name:       name,
			Unit:       unit,
			Value:      value,
			Attributes: clone(a),
			Context:    maps.Clone(v.parent),
			At:         time.Now(),
		},
	)
}
