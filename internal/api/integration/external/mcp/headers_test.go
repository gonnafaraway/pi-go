package mcp

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestToolHeaders(t *testing.T) {
	schema := object{"properties": object{
		"region": object{"type": "string", "x-mcp-header": "Region"},
		"flags": object{
			"properties": object{"enabled": object{"type": []any{"null", "boolean"}, "x-mcp-header": "Enabled"}},
		},
		"n":     object{"type": "integer", "x-mcp-header": "Count"},
		"other": object{"default": object{"x-mcp-header": "invalid"}},
	}}
	bindings, ok := toolHeaders(schema)
	if !ok || len(bindings) != 3 {
		t.Fatal(bindings)
	}
	expected := http.Header{
		"Mcp-Param-Region":  {"=?base64?Y2Fmw6k=?="},
		"Mcp-Param-Enabled": {"false"},
		"Mcp-Param-Count":   {"9007199254740993"},
	}
	headers := make(http.Header)
	args := json.RawMessage(`{"region":"café","flags":{"enabled":false},"n":9007199254740993,"other":"secret"}`)
	if err := addToolHeaders(headers, bindings, args); err != nil {
		t.Fatal(err)
	}
	if len(headers) != len(expected) {
		t.Fatal(headers)
	}
	for key := range expected {
		if headers.Get(key) != expected.Get(key) {
			t.Fatal(key, headers)
		}
	}
	for _, data := range []string{`{}`, `{"region":null,"n":1.5,"flags":true}`, `{"region":[],"n":{}}`} {
		h := make(http.Header)
		if err := addToolHeaders(h, bindings, json.RawMessage(data)); err != nil || len(h) != 0 {
			t.Fatal(h, err)
		}
	}
	for _, text := range []string{"a\r\nb", " café", " foo", "foo ", "=?base64?abc?="} {
		if encoded := encodeHeader(
			text,
		); encoded == text || !strings.HasPrefix(encoded, "=?base64?") ||
			strings.ContainsAny(encoded, "\r\n") {
			t.Fatal(encoded)
		}
	}
}

func TestInvalidToolHeaders(t *testing.T) {
	field := object{"type": "string", "x-mcp-header": "Region"}
	for _, schema := range []object{
		field,
		{"$defs": object{"x": field}},
		{"properties": object{"x": object{"anyOf": []any{field}}}},
		{"properties": object{"x": object{"items": field}}},
		{"properties": object{"x": field, "y": object{"type": "integer", "x-mcp-header": "region"}}},
	} {
		if _, ok := toolHeaders(schema); ok {
			t.Fatal(schema)
		}
	}
	for _, header := range []any{"", "a:b", "a b", "a\nb", "café", 42, nil} {
		if _, ok := toolHeaders(
			object{"properties": object{"x": object{"type": "string", "x-mcp-header": header}}},
		); ok {
			t.Fatal(header)
		}
	}
	for _, kind := range []any{"object", "array", "number", "null", nil, []any{"boolean", "string"}} {
		if _, ok := toolHeaders(object{"properties": object{"x": object{"type": kind, "x-mcp-header": "Test"}}}); ok {
			t.Fatal(kind)
		}
	}
}
