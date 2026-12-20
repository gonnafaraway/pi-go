package replica

import (
	"strings"
)

type expression func(Row) (any, error)

// jsonCell distinguishes a stored JSON null from clearing a nullable column.
type jsonCell struct{ value any }

func constant(value any) expression {
	return func(Row) (any, error) { return value, nil }
}

func (s Schema) expression(raw any, depth int) (expression, error) {
	if depth > 64 {
		return nil, errExpression
	}
	if raw == nil || scalar(raw) {
		return constant(raw), nil
	}
	op, v := node(raw)
	args, _ := v.([]any)
	switch op {
	case "json":
		return constant(jsonCell{value: v}), nil
	case "col":
		name, _ := v.(string)
		col, ok := s.Columns[name]
		if !ok {
			return nil, errExpression
		}
		return func(row Row) (any, error) {
			value, present := row.Values[name]
			if present && col.Type == "json" {
				return jsonCell{value: value}, nil
			}
			return value, nil
		}, nil
	case "when":
		if len(args) != 3 {
			return nil, errExpression
		}
		check, err := s.where(args[0], depth+1)
		if err != nil {
			return nil, err
		}
		onYes, err := s.expression(args[1], depth+1)
		if err != nil {
			return nil, err
		}
		onNo, err := s.expression(args[2], depth+1)
		if err != nil {
			return nil, err
		}
		return func(row Row) (any, error) {
			if check(row) == yes {
				return onYes(row)
			}
			return onNo(row)
		}, nil
	case "replacePrefix":
		if len(args) != 3 {
			return nil, errExpression
		}
		from, ok1 := args[1].(string)
		to, ok2 := args[2].(string)
		if !ok1 || !ok2 {
			return nil, errExpression
		}
		subject, err := s.expression(args[0], depth+1)
		if err != nil {
			return nil, err
		}
		return func(row Row) (any, error) {
			value, err := subject(row)
			if err != nil || value == nil {
				return value, err
			}
			text, ok := value.(string)
			if !ok {
				return nil, errExpression
			}
			if suffix, match := strings.CutPrefix(text, from); match {
				if len(suffix)+len(to) > maxLineBytes {
					return nil, errExpression
				}
				return to + suffix, nil
			}
			return text, nil
		}, nil
	case "add", "sub", "max", "min", "concat", "coalesce":
		if len(args) != 2 {
			return nil, errExpression
		}
		left, err := s.expression(args[0], depth+1)
		if err != nil {
			return nil, err
		}
		right, err := s.expression(args[1], depth+1)
		if err != nil {
			return nil, err
		}
		return binary(op, left, right), nil
	}
	return nil, errExpression
}

func binary(op string, left, right expression) expression {
	return func(row Row) (any, error) {
		a, err := left(row)
		if err != nil {
			return nil, err
		}
		if op == "coalesce" {
			if a != nil {
				return a, nil
			}
			return right(row)
		}
		b, err := right(row)
		if err != nil || a == nil || b == nil {
			return nil, err
		}
		if op == "concat" {
			l, lok := a.(string)
			r, rok := b.(string)
			if !lok || !rok || len(l)+len(r) > maxLineBytes {
				return nil, errExpression
			}
			return l + r, nil
		}
		if op == "min" || op == "max" {
			if !scalar(a) || !scalar(b) {
				return nil, errExpression
			}
			order := compareValues(a, b)
			if op == "min" && order <= 0 || op == "max" && order >= 0 {
				return a, nil
			}
			return b, nil
		}
		l, lok := a.(float64)
		r, rok := b.(float64)
		if !lok || !rok {
			return nil, errExpression
		}
		if op == "add" {
			return l + r, nil
		}
		return l - r, nil
	}
}
