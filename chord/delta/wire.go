package delta

import (
	"encoding/json"
	"maps"
	"slices"
)

type Encoder struct {
	seen map[string]bool
	ids  map[string]int
}

func (e *Encoder) Encode(batch Batch) (Batch, error) {
	for _, op := range batch {
		if err := shape(op); err != nil {
			return nil, err
		}
	}
	if e.ids == nil {
		e.ids = map[string]int{}
		e.seen = map[string]bool{}
	}
	prev := ""
	out := Batch{}
	for _, op := range batch {
		if op[0] == "r" {
			clear(e.ids)
			clear(e.seen)
			prev = ""
			out = append(out, op)
			continue
		}
		data, _ := json.Marshal(op[1])
		key := string(data)
		if key == prev {
			out = append(out, append(Op{op[0]}, op[2:]...))
			continue
		}
		prev = key
		ref := op[1]
		if id, ok := e.ids[key]; ok {
			ref = id
		} else if e.seen[key] {
			id := len(e.ids)
			e.ids[key] = id
			ref = id
			out = append(out, Op{"#", id, op[1]})
		} else {
			e.seen[key] = true
		}
		out = append(out, append(Op{op[0], ref}, op[2:]...))
	}
	return out, nil
}

type Decoder struct{ paths map[int][]any }

func (d *Decoder) Decode(wire Batch) (Batch, error) {
	paths := maps.Clone(d.paths)
	if paths == nil {
		paths = map[int][]any{}
	}
	var prev []any
	out := Batch{}
	for _, op := range wire {
		if len(op) == 0 {
			return nil, ErrShape
		}
		switch op[0] {
		case "#":
			if len(op) != 3 {
				return nil, ErrShape
			}
			id, ok := index(op[1])
			if !ok {
				return nil, ErrShape
			}
			path, ok := safe(op[2])
			if !ok {
				return nil, ErrPath
			}
			paths[id] = slices.Clone(path)
			continue
		case "r":
			if len(op) != 2 {
				return nil, ErrShape
			}
			clear(paths)
			prev = nil
			out = append(out, op)
			continue
		}
		arity := 3
		switch op[0] {
		case "d":
			arity = 2
		case "p":
			arity = 5
		}
		var expanded Op
		switch len(op) {
		case arity - 1:
			if prev == nil {
				return nil, ErrPath
			}
			expanded = append(Op{op[0], prev}, op[1:]...)
		case arity:
			if id, ok := index(op[1]); ok {
				prev = paths[id]
			} else {
				prev, _ = safe(op[1])
			}
			if prev == nil {
				return nil, ErrPath
			}
			expanded = append(Op{op[0], prev}, op[2:]...)
		default:
			return nil, ErrShape
		}
		if err := shape(expanded); err != nil {
			return nil, err
		}
		out = append(out, expanded)
	}
	d.paths = paths
	return out, nil
}
