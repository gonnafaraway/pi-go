// Package schema builds and validates JSON Schema for agent tools.
package schema

import (
	validation "github.com/gonnafaraway/pi-go/internal/api/usecase/schema"
)

type (
	Schema    = validation.Schema
	Validator = validation.Validator
	Issue     = validation.Issue
)

func Str(options ...Schema) Schema {
	return validation.Str(options...)
}

func Int(options ...Schema) Schema {
	return validation.Int(options...)
}

func Num(options ...Schema) Schema {
	return validation.Num(options...)
}

func Bool(options ...Schema) Schema {
	return validation.Bool(options...)
}

func Null() Schema {
	return validation.Null()
}

func Literal(v any) Schema {
	return validation.Literal(v)
}

func Enum(values ...any) Schema {
	return validation.Enum(values...)
}

func Union(variants ...Schema) Schema {
	return validation.Union(variants...)
}

func Nullable(s Schema) Schema {
	return validation.Nullable(s)
}

func Array(item Schema, options ...Schema) Schema {
	return validation.Array(item, options...)
}

func Tuple(items ...Schema) Schema {
	return validation.Tuple(items...)
}

func Dictionary(item Schema) Schema {
	return validation.Dictionary(item)
}

func Object(fields map[string]Schema, optional ...string) Schema {
	return validation.Object(fields, optional...)
}

func Recursive(id string, build func(Schema) Schema) Schema {
	return validation.Recursive(id, build)
}

// Strict returns a provider schema in which every object is closed and
// optional properties accept null. Validation of the returned tool arguments
// still uses the original schema. Reject can narrow the provider's dialect.
func Strict(doc Schema, reject func(string, any) bool) (Schema, error) {
	return validation.Strict(doc, reject)
}

func Compile(doc any) (*Validator, error) {
	return validation.Compile(doc)
}
