// Package schema builds and validates JSON Schema for agent tools.
package schema

import (
	"maps"
	"slices"
)

type Schema = map[string]any

func typed(name string, options []Schema) Schema {
	result := Schema{"type": name}
	for _, opts := range options {
		maps.Copy(result, opts)
	}
	return result
}
func Str(options ...Schema) Schema    { return typed("string", options) }
func Int(options ...Schema) Schema    { return typed("integer", options) }
func Num(options ...Schema) Schema    { return typed("number", options) }
func Bool(options ...Schema) Schema   { return typed("boolean", options) }
func Null() Schema                    { return typed("null", nil) }
func Literal(v any) Schema            { return Schema{"const": v} }
func Enum(values ...any) Schema       { return Schema{"enum": values} }
func Union(variants ...Schema) Schema { return Schema{"anyOf": variants} }
func Nullable(s Schema) Schema        { return Union(s, Null()) }
func Array(item Schema, options ...Schema) Schema {
	s := typed("array", options)
	s["items"] = item
	return s
}

func Tuple(items ...Schema) Schema {
	s := Schema{"type": "array", "minItems": len(items), "items": false}
	if len(items) > 0 {
		s["prefixItems"] = items
	}
	return s
}

func Dictionary(item Schema) Schema { return Schema{"type": "object", "additionalProperties": item} }

func Object(fields map[string]Schema, optional ...string) Schema {
	required := []string{}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if !slices.Contains(optional, name) {
			required = append(required, name)
		}
	}
	return Schema{
		"type":                 "object",
		"required":             required,
		"properties":           maps.Clone(fields),
		"additionalProperties": false,
	}
}

func Recursive(id string, build func(Schema) Schema) Schema {
	s := maps.Clone(build(Schema{"$ref": id}))
	s["$id"] = id
	return s
}
