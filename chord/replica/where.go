package replica

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

// Conditions retain SQLite's unknown value for NULL through AND, OR and NOT.
type truth int8

const (
	unknown truth = iota
	no
	yes
)

type condition func(Row) truth

var errExpression = errors.New("invalid Chord table expression")

func truthOf(value bool) truth {
	if value {
		return yes
	}
	return no
}

func node(raw any) (string, any) {
	obj, ok := raw.(map[string]any)
	if ok && len(obj) == 1 {
		for name, value := range obj {
			return name, value
		}
	}
	return "", nil
}

func scalar(value any) bool {
	switch value.(type) {
	case string, float64, bool:
		return true
	}
	return false
}

func numeric(value any) float64 {
	switch n := value.(type) {
	case float64:
		return n
	case bool:
		if n {
			return 1
		}
	}
	return 0
}

func compareValues(a, b any) int {
	left, lok := a.(string)
	right, rok := b.(string)
	switch {
	case lok && rok:
		return strings.Compare(left, right)
	case lok:
		return 1
	case rok:
		return -1
	default:
		return cmp.Compare(numeric(a), numeric(b))
	}
}

func compare(op string, left, right any) truth {
	if left == nil {
		return unknown
	}
	if op == "prefix" {
		s, ok := left.(string)
		return truthOf(ok && strings.HasPrefix(s, right.(string)))
	}
	n := compareValues(left, right)
	switch op {
	case "eq":
		return truthOf(n == 0)
	case "ne":
		return truthOf(n != 0)
	case "gt":
		return truthOf(n > 0)
	case "gte":
		return truthOf(n >= 0)
	case "lt":
		return truthOf(n < 0)
	default:
		return truthOf(n <= 0)
	}
}

func (s Schema) where(raw any, depth int) (condition, error) {
	if depth > 16 {
		return nil, errExpression
	}
	op, v := node(raw)
	args, ok := v.([]any)
	switch op {
	case "and", "or":
		if !ok {
			return nil, errExpression
		}
		var checks []condition
		for _, arg := range args {
			check, err := s.where(arg, depth+1)
			if err != nil {
				return nil, err
			}
			checks = append(checks, check)
		}
		return combine(op, checks), nil
	case "not":
		check, err := s.where(v, depth+1)
		if err != nil {
			return nil, err
		}
		return func(row Row) truth {
			result := check(row)
			if result == unknown {
				return unknown
			}
			return truthOf(result == no)
		}, nil
	case "isNull":
		name, _ := v.(string)
		column, ok := s.conditionColumn(name)
		if !ok || column.Host != "" {
			return nil, errExpression
		}
		return func(row Row) truth { return truthOf(name != "$v" && row.Values[name] == nil) }, nil
	}
	if len(args) != 2 {
		return nil, errExpression
	}
	name, _ := args[0].(string)
	column, ok := s.conditionColumn(name)
	if !ok || column.Host != "" && op != "eq" && op != "ne" && op != "inArray" {
		return nil, errExpression
	}
	if op == "inArray" {
		return column.membership(name, args[1])
	}
	switch op {
	case "eq", "ne", "gt", "lt", "gte", "lte":
	case "prefix":
		if column.Type != "str" {
			return nil, errExpression
		}
	default:
		return nil, errExpression
	}
	if !column.accepts(args[1]) {
		return nil, errExpression
	}
	return func(row Row) truth {
		return compare(op, conditionValue(row, name), args[1])
	}, nil
}

func (s Schema) conditionColumn(name string) (Column, bool) {
	if name == "$v" {
		return Column{Type: "int"}, true
	}
	c, ok := s.Columns[name]
	return c, ok && c.Type != "json"
}

func conditionValue(row Row, name string) any {
	if name == "$v" {
		return float64(row.Version)
	}
	return row.Values[name]
}

// SQLite defines even NULL IN () as false. For non-empty sets, preserve
// unknown on missing columns so NOT cannot turn a NULL into a match.
func (c Column) membership(name string, raw any) (condition, error) {
	values, ok := raw.([]any)
	if !ok {
		return nil, errExpression
	}
	if len(values) == 0 {
		return func(Row) truth { return no }, nil
	}
	for _, v := range values {
		if !c.accepts(v) {
			return nil, errExpression
		}
	}
	// The expression is compiled once and used for every row in the write.
	// Avoid building a hash table for short lists.
	if len(values) <= 8 {
		return func(row Row) truth {
			value := conditionValue(row, name)
			if value == nil {
				return unknown
			}
			return truthOf(slices.Contains(values, value))
		}, nil
	}
	index := make(map[any]struct{}, len(values))
	for _, v := range values {
		index[v] = struct{}{}
	}
	return func(row Row) truth {
		value := conditionValue(row, name)
		if value == nil {
			return unknown
		}
		_, ok := index[value]
		return truthOf(ok)
	}, nil
}

func combine(op string, checks []condition) condition {
	initial, stop := yes, no
	if op == "or" {
		initial, stop = no, yes
	}
	return func(row Row) truth {
		result := initial
		for _, check := range checks {
			value := check(row)
			if value == stop {
				return stop
			}
			if value == unknown {
				result = unknown
			}
		}
		return result
	}
}
