package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Strict returns a provider schema in which every object is closed and
// optional properties accept null. Validation of the returned tool arguments
// still uses the original schema. Reject can narrow the provider's dialect.
func Strict(doc Schema, reject func(string, any) bool) (Schema, error) {
	// Normalize typed builder maps and slices while making a private copy.
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var root Schema
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	if root["type"] != "object" {
		return nil, errors.New("root schema must have type object")
	}
	if err := strictNode(root, reject); err != nil {
		return nil, err
	}
	return root, nil
}

func strictNode(value any, reject func(string, any) bool) error {
	node, ok := value.(Schema)
	if !ok {
		return errors.New("expected a schema object")
	}
	for key, v := range node {
		switch key {
		case "$ref", "$defs", "definitions", "allOf", "oneOf", "patternProperties", "dependentSchemas",
			"dependencies", "unevaluatedProperties", "propertyNames", "contains", "prefixItems", "not", "if", "then", "else":
			return fmt.Errorf("unsupported keyword %s", key)
		}
		if reject != nil && reject(key, v) {
			return fmt.Errorf("provider does not support %s", key)
		}
	}
	if node["type"] == nil && node["anyOf"] == nil && node["enum"] == nil {
		return errors.New("schema without a type")
	}
	if raw, exists := node["anyOf"]; exists {
		variants, ok := raw.([]any)
		if !ok || len(variants) == 0 {
			return errors.New("anyOf requires at least one schema")
		}
		for _, variant := range variants {
			s, _ := variant.(Schema)
			if hasType(s, "object") || hasType(s, "array") || s["properties"] != nil || s["items"] != nil {
				return errors.New("structured unions are unsupported")
			}
			if err := strictNode(variant, reject); err != nil {
				return err
			}
		}
	}
	if item, exists := node["items"]; exists {
		if err := strictNode(item, reject); err != nil {
			return fmt.Errorf("items: %w", err)
		}
	}
	if node["type"] == "object" {
		return strictObject(node, reject)
	}
	if _, ok := node["properties"]; ok {
		return errors.New("properties require type object")
	}
	return nil
}

func strictObject(node Schema, reject func(string, any) bool) error {
	if v, ok := node["additionalProperties"]; ok && v != false {
		return errors.New("open object schemas are unsupported")
	}
	props, ok := node["properties"].(Schema)
	if _, exists := node["properties"]; exists && !ok {
		return errors.New("properties must be a schema map")
	}
	required := make(map[string]bool)
	if value, exists := node["required"]; exists {
		list, ok := value.([]any)
		if !ok {
			return errors.New("required must be a string array")
		}
		for _, item := range list {
			name, ok := item.(string)
			if !ok || props[name] == nil {
				return errors.New("invalid or unknown required property")
			}
			required[name] = true
		}
	}
	names := slices.Sorted(maps.Keys(props))
	for _, name := range names {
		prop := props[name]
		if err := strictNode(prop, reject); err != nil {
			return fmt.Errorf("property %q: %w", name, err)
		}
		if !required[name] && !allowsNull(prop) {
			props[name] = Schema{"anyOf": []any{prop, Null()}}
		}
	}
	if names == nil {
		names = []string{}
	}
	node["required"] = names
	node["additionalProperties"] = false
	return nil
}

func hasType(node Schema, name string) bool {
	types, _ := node["type"].([]any)
	return node["type"] == name || slices.Contains(types, any(name))
}

func allowsNull(value any) bool {
	node, _ := value.(Schema)
	if hasType(node, "null") {
		return true
	}
	if v, ok := node["const"]; ok && v == nil {
		return true
	}
	enum, _ := node["enum"].([]any)
	variants, _ := node["anyOf"].([]any)
	return slices.Contains(enum, nil) || slices.ContainsFunc(variants, allowsNull)
}
