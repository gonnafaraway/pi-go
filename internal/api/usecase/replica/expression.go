package replica

import (
	"math"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

type expression func(Row) (any, error)

// jsonCell distinguishes a stored JSON null from clearing a nullable column.
type jsonCell struct{ value any }

func constant(value any) expression {
	return func(Row) (any, error) { return value, nil }
}

type compiledExpression struct {
	eval     expression
	nullable bool
}

// Check both branches against the destination, even for an empty update.
// Only coalesce can remove nullability from an optional operand.
func (s Schema) expression(raw any, dst Column, depth int) (compiledExpression, error) {
	if depth > 64 {
		return compiledExpression{}, errExpression
	}
	if raw == nil {
		return compiledExpression{eval: constant(nil), nullable: true}, nil
	}
	op, v := node(raw)
	if dst.Type == "json" {
		if op != "json" {
			return compiledExpression{}, errExpression
		}
		return compiledExpression{eval: constant(jsonCell{value: v})}, nil
	}
	if dst.accepts(raw) {
		return compiledExpression{eval: constant(raw)}, nil
	}
	if dst.Host != "" {
		return compiledExpression{}, errExpression
	}
	args, _ := v.([]any)
	switch op {
	case "col":
		name, _ := v.(string)
		col, ok := s.Columns[name]
		if !ok || col.Type != dst.Type || col.Host != "" {
			return compiledExpression{}, errExpression
		}
		return compiledExpression{
			eval: func(row Row) (any, error) { return row.Values[name], nil }, nullable: col.Optional,
		}, nil
	case "replacePrefix":
		if len(args) != 3 || dst.Type != "str" {
			return compiledExpression{}, errExpression
		}
		from, ok1 := args[1].(string)
		to, ok2 := args[2].(string)
		if !ok1 || !ok2 {
			return compiledExpression{}, errExpression
		}
		subject, err := s.expression(args[0], dst, depth+1)
		if err != nil {
			return compiledExpression{}, err
		}
		return compiledExpression{eval: replacePrefix(subject.eval, from, to), nullable: subject.nullable}, nil
	case "when":
		if len(args) != 3 {
			return compiledExpression{}, errExpression
		}
		check, err := s.where(args[0], 0)
		if err != nil {
			return compiledExpression{}, err
		}
		a, b, err := s.operands(args[1:], dst, depth)
		if err != nil {
			return compiledExpression{}, err
		}
		eval := func(row Row) (any, error) {
			if check(row) == yes {
				return a.eval(row)
			}
			return b.eval(row)
		}
		return compiledExpression{eval: eval, nullable: a.nullable || b.nullable}, nil
	}
	if !binaryAllowed(op, dst.Type) {
		return compiledExpression{}, errExpression
	}
	a, b, err := s.operands(args, dst, depth)
	if err != nil {
		return compiledExpression{}, err
	}
	nullable := a.nullable || b.nullable
	if op == "coalesce" {
		nullable = a.nullable && b.nullable
	}
	return compiledExpression{eval: binary(op, a.eval, b.eval), nullable: nullable}, nil
}

func (s Schema) operands(args []any, dst Column, depth int) (compiledExpression, compiledExpression, error) {
	if len(args) != 2 {
		return compiledExpression{}, compiledExpression{}, errExpression
	}
	left, err := s.expression(args[0], dst, depth+1)
	if err != nil {
		return compiledExpression{}, compiledExpression{}, err
	}
	right, err := s.expression(args[1], dst, depth+1)
	return left, right, err
}

func binaryAllowed(op, kind string) bool {
	switch op {
	case "add", "sub":
		return kind == "int"
	case "max", "min":
		return kind == "int" || kind == "num"
	case "concat":
		return kind == "str"
	case "coalesce":
		return true
	}
	return false
}

func replacePrefix(subject expression, from, to string) expression {
	return func(row Row) (any, error) {
		value, err := subject(row)
		if err != nil || value == nil {
			return value, err
		}
		text, ok := value.(string)
		if !ok {
			return nil, errExpression
		}
		// SQLite substr() stops at the first zero byte. A non-match still
		// returns the complete original value through the CASE fallback.
		subjectText, _, _ := strings.Cut(text, "\x00")
		if suffix, match := strings.CutPrefix(subjectText, from); match {
			if len(suffix)+len(to) > maxLineBytes {
				return nil, errExpression
			}
			return to + suffix, nil
		}
		return text, nil
	}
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
		result := l - r
		if op == "add" {
			result = l + r
		}
		if math.Abs(result) > chord.MaxSafeInteger {
			return nil, errExpression
		}
		return result, nil
	}
}
