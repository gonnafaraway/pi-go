package delta

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// Diff produces deterministic operations without modifying either revision.
func Diff(base, next any) Batch {
	result := Batch{}
	var visit func([]any, any, any)
	visit = func(path []any, a, b any) {
		if reflect.DeepEqual(a, b) {
			return
		}
		set := func() {
			if len(path) == 0 {
				result = append(result, Op{"r", b})
			} else {
				result = append(result, Op{"s", path, b})
			}
		}
		switch x := a.(type) {
		case map[string]any:
			y, ok := b.(map[string]any)
			if !ok {
				set()
				return
			}
			keys := maps.Clone(x)
			if keys == nil {
				keys = map[string]any{}
			}
			maps.Copy(keys, y)
			for k := range keys {
				if reserved(k) && !reflect.DeepEqual(x, y) {
					set()
					return
				}
			}
			for _, k := range slices.Sorted(maps.Keys(keys)) {
				left, old := x[k]
				right, newKey := y[k]
				p := append(slices.Clone(path), k)
				switch {
				case !newKey:
					result = append(result, Op{"d", p})
				case !old:
					result = append(result, Op{"s", p, right})
				default:
					visit(p, left, right)
				}
			}
		case []any:
			y, ok := b.([]any)
			if !ok {
				set()
				return
			}
			i, j := 0, 0
			for i < min(len(x), len(y)) && reflect.DeepEqual(x[i], y[i]) {
				i++
			}
			for j < min(len(x), len(y))-i && reflect.DeepEqual(x[len(x)-1-j], y[len(y)-1-j]) {
				j++
			}
			result = append(result, Op{"p", path, i, len(x) - i - j, append([]any{}, y[i:len(y)-j]...)})
		case string:
			if y, ok := b.(string); ok && len(path) > 0 && strings.HasPrefix(y, x) {
				result = append(result, Op{"a", path, y[len(x):]})
				return
			}
			set()
		default:
			set()
		}
	}
	visit([]any{}, base, next)
	return result
}

var ErrStale = errors.New("stale or foreign revision")

type Tracker struct {
	mu      sync.Mutex
	value   any
	version uint64
}
type Prepared struct {
	owner       *Tracker
	version     uint64
	Base, Value any
	Ops         Batch
}

func clone(value any) (any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(data, &out)
	return out, err
}

func Track(initial any) (*Tracker, error) {
	v, err := clone(initial)
	if err != nil {
		return nil, err
	}
	return &Tracker{value: v}, nil
}

// Value returns the current immutable revision. Do not edit its containers.
func (t *Tracker) Value() any { t.mu.Lock(); defer t.mu.Unlock(); return t.value }

// Prepare runs edit on a detached draft. Returning an error aborts the change.
func (t *Tracker) Prepare(edit func(any) (any, error)) (*Prepared, error) {
	t.mu.Lock()
	base, version := t.value, t.version
	t.mu.Unlock()
	draft, err := clone(base)
	if err != nil {
		return nil, err
	}
	updated, err := edit(draft)
	if err != nil {
		return nil, err
	}
	value, err := clone(updated)
	if err != nil {
		return nil, err
	}
	return &Prepared{t, version, base, value, Diff(base, value)}, nil
}

func (t *Tracker) Adopt(p *Prepared) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p == nil || p.owner != t || p.version != t.version {
		return ErrStale
	}
	t.value = p.Value
	t.version++
	return nil
}
