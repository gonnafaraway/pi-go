// Package delta applies and encodes Chord JSON operation batches.
// Values use encoding/json containers, shared immutably across revisions.
package delta

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf16"
)

type (
	Op    []any
	Batch []Op
)

var (
	ErrPath  = errors.New("invalid delta path")
	ErrShape = errors.New("invalid delta operation")
)

func index(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, x >= 0
	case float64:
		if x >= 0 && x <= 9007199254740991 && math.Trunc(x) == x {
			return int(x), int(x) >= 0 && float64(int(x)) == x
		}
	}
	return 0, false
}
func reserved(s string) bool { return s == "constructor" || s == "prototype" || s == "__proto__" }
func safe(value any) ([]any, bool) {
	path, ok := value.([]any)
	if !ok || path == nil {
		return nil, false
	}
	for _, part := range path {
		if k, ok := part.(string); ok {
			if reserved(k) {
				return nil, false
			}
		} else if _, ok = index(part); !ok {
			return nil, false
		}
	}
	return path, true
}

func shape(op Op) error {
	if len(op) < 2 {
		return ErrShape
	}
	if op[0] == "r" && len(op) == 2 {
		return nil
	}
	path, ok := safe(op[1])
	if !ok || len(path) == 0 && op[0] != "p" && op[0] != "m" {
		return ErrPath
	}
	switch op[0] {
	case "s":
		if len(op) == 3 {
			return nil
		}
	case "d":
		if len(op) == 2 {
			return nil
		}
	case "a":
		if len(op) == 3 {
			if _, ok := op[2].(string); ok {
				return nil
			}
		}
	case "t":
		if len(op) == 3 {
			if _, ok := index(op[2]); ok {
				return nil
			}
		}
	case "p":
		if len(op) == 5 {
			_, a := index(op[2])
			_, b := index(op[3])
			items, c := op[4].([]any)
			if a && b && c && items != nil {
				return nil
			}
		}
	case "m":
		if len(op) == 3 {
			order, ok := op[2].([]any)
			if !ok || order == nil {
				return ErrShape
			}
			seen := make([]bool, len(order))
			for _, v := range order {
				i, ok := index(v)
				if !ok || i >= len(order) || seen[i] {
					return ErrShape
				}
				seen[i] = true
			}
			return nil
		}
	}
	return ErrShape
}

// appendRun combines consecutive text fragments for the same field. Every
// path segment must equal a previously validated string or numeric index.
func appendRun(batch Batch) (Op, int) {
	first := batch[0]
	path := first[1].([]any)
	n, size := 1, len(first[2].(string))
	for _, op := range batch[1:] {
		if len(op) != 3 || op[0] != "a" {
			break
		}
		other, ok := op[1].([]any)
		if !ok || !slices.Equal(path, other) {
			break
		}
		part, ok := op[2].(string)
		if !ok {
			break
		}
		size += len(part)
		n++
	}
	if n == 1 {
		return first, n
	}
	var text strings.Builder
	text.Grow(size)
	for _, op := range batch[:n] {
		text.WriteString(op[2].(string))
	}
	return Op{"a", path, text.String()}, n
}

// Apply replays batches without mutating earlier revisions or the input operations.
func Apply(base any, batches ...Batch) (any, error) {
	value := base
	for _, batch := range batches {
		for i := 0; i < len(batch); {
			op := batch[i]
			if err := shape(op); err != nil {
				return nil, fmt.Errorf("operation %d: %w", i, err)
			}
			if op[0] == "r" {
				value = op[1]
				i++
				continue
			}
			count := 1
			if op[0] == "a" {
				op, count = appendRun(batch[i:])
			}
			var err error
			value, err = change(value, op[1].([]any), op)
			if err != nil {
				return nil, fmt.Errorf("operation %d: %w", i, err)
			}
			i += count
		}
	}
	return value, nil
}

func change(v any, path []any, op Op) (any, error) {
	if len(path) == 0 {
		return replace(v, op)
	}
	switch x := v.(type) {
	case map[string]any:
		k, ok := path[0].(string)
		if !ok {
			return nil, ErrPath
		}
		next := maps.Clone(x)
		if len(path) == 1 && op[0] == "d" {
			delete(next, k)
			return next, nil
		}
		updated, err := change(x[k], path[1:], op)
		if err != nil {
			return nil, err
		}
		if next == nil {
			next = map[string]any{}
		}
		next[k] = updated
		return next, nil
	case []any:
		i, ok := index(path[0])
		if !ok || i > len(x) {
			return nil, ErrPath
		}
		next := slices.Clone(x)
		if len(path) == 1 && op[0] == "s" && i == len(x) {
			return append(next, op[2]), nil
		}
		if i == len(x) {
			return nil, ErrPath
		}
		if len(path) == 1 && op[0] == "d" {
			return slices.Delete(next, i, i+1), nil
		}
		updated, err := change(x[i], path[1:], op)
		if err != nil {
			return nil, err
		}
		next[i] = updated
		return next, nil
	}
	return nil, ErrPath
}

func replace(v any, op Op) (any, error) {
	switch op[0] {
	case "s":
		return op[2], nil
	case "a", "t":
		s, ok := v.(string)
		if !ok {
			return nil, ErrPath
		}
		if op[0] == "a" {
			return s + op[2].(string), nil
		}
		n, _ := index(op[2])
		units := utf16.Encode([]rune(s))
		return string(utf16.Decode(units[min(n, len(units)):])), nil
	case "m":
		a, ok := v.([]any)
		order := op[2].([]any)
		if !ok || len(order) != len(a) {
			return nil, ErrPath
		}
		result := make([]any, len(a))
		for i, item := range order {
			j, _ := index(item)
			result[i] = a[j]
		}
		return result, nil
	case "p":
		a, ok := v.([]any)
		start, _ := index(op[2])
		count, _ := index(op[3])
		if !ok || start > len(a) || count > len(a)-start {
			return nil, ErrPath
		}
		result := make([]any, 0, len(a)-count+len(op[4].([]any)))
		result = append(result, a[:start]...)
		result = append(result, op[4].([]any)...)
		return append(result, a[start+count:]...), nil
	}
	return nil, ErrShape
}
