package schema

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

func convert(s *js.Schema, v any, depth int, budget *int) any {
	if s == nil || depth >= 96 || *budget <= 0 {
		return v
	}
	*budget--
	if v == nil && s.Validate(nil) == nil {
		return nil
	}
	child := func(sub *js.Schema, value any) any { return convert(sub, value, depth+1, budget) }
	if s.Ref != nil {
		v = child(s.Ref, v)
	}
	for _, sub := range s.AllOf {
		v = child(sub, v)
	}
	for _, branches := range [][]*js.Schema{s.AnyOf, s.OneOf} {
		for _, sub := range branches {
			if *budget <= 0 {
				return v
			}
			if candidate := child(sub, v); sub.Validate(candidate) == nil {
				v = candidate
				break
			}
		}
	}
	if s.Types != nil {
		types := s.Types.ToStrings()
		if len(types) == 1 && types[0] == "array" {
			if _, ok := v.([]any); !ok {
				v = []any{v}
			}
		} else if s.Validate(v) != nil {
			for _, kind := range types {
				candidate := primitive(kind, v)
				if s.Validate(candidate) == nil {
					v = candidate
					break
				}
			}
		}
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for name, item := range x {
			prop, matched := s.Properties[name]
			if matched {
				if item == nil && !slices.Contains(s.Required, name) && prop.Validate(nil) != nil {
					continue
				}
				item = child(prop, item)
			}
			for pattern, sub := range s.PatternProperties {
				if pattern.MatchString(name) {
					matched = true
					item = child(sub, item)
				}
			}
			if !matched {
				if sub, ok := s.AdditionalProperties.(*js.Schema); ok {
					item = child(sub, item)
				}
			}
			out[name] = item
		}
		return out
	case []any:
		out := slices.Clone(x)
		prefix := s.PrefixItems
		rest := s.Items2020
		switch items := s.Items.(type) {
		case []*js.Schema:
			prefix = items
		case *js.Schema:
			rest = items
		}
		for i, item := range x {
			sub := rest
			if i < len(prefix) {
				sub = prefix[i]
			}
			out[i] = child(sub, item)
		}
		return out
	}
	return v
}

func primitive(kind string, v any) any {
	switch v.(type) {
	case map[string]any, []any:
		return v
	}
	text := strings.TrimSpace(fmt.Sprint(v))
	switch kind {
	case "string":
		if v == nil {
			return "null"
		}
		return fmt.Sprint(v)
	case "integer", "number":
		if v == true {
			return 1
		}
		if v == false || v == nil {
			return 0
		}
		if n, err := strconv.ParseFloat(text, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
			if kind == "integer" {
				n = math.Trunc(n)
			}
			return json.Number(strconv.FormatFloat(n, 'f', -1, 64))
		}
	case "boolean":
		if text == "true" || text == "1" {
			return true
		}
		if text == "false" || text == "0" || v == nil {
			return false
		}
	case "null":
		if text == "" || text == "null" || text == "0" || v == false {
			return nil
		}
	}
	return v
}
