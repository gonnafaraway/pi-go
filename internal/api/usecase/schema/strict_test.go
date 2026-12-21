package schema

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStrictAndValidate(t *testing.T) {
	input := Object(map[string]Schema{
		"files": Array(Object(map[string]Schema{"path": Str(), "limit": Int()}, "limit")),
		"meta":  Nullable(Str()),
	}, "meta")
	before, _ := json.Marshal(input)
	strict, err := Strict(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(input)
	if !bytes.Equal(before, after) {
		t.Fatal("mutated the local schema")
	}
	local, err := Compile(input)
	if err != nil {
		t.Fatal(err)
	}
	request, err := Compile(strict)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	raw := json.RawMessage(`{"files":[{"path":"file","limit":null}],"meta":null}`)
	if json.Unmarshal(raw, &value) != nil || !request.Check(value) {
		t.Fatal(request.Errors(value))
	}
	normalized, err := local.Parse(raw)
	if err != nil || string(normalized) != `{"files":[{"path":"file"}],"meta":null}` {
		t.Fatal(string(normalized), err)
	}
	if request.Check(map[string]any{"files": []any{}}) {
		t.Fatal("accepted a missing nullable key")
	}
	if request.Check(map[string]any{"files": []any{}, "meta": nil, "extra": 123}) {
		t.Fatal("accepted additional property")
	}
}

func TestStrictSchemaParity(t *testing.T) {
	type testCase struct {
		Input  Schema `json:"input"`
		Output Schema `json:"output"`
	}
	var cases []testCase
	check := func(s Schema, valid bool) {
		t.Helper()
		out, err := Strict(s, nil)
		if (err == nil) != valid {
			t.Fatalf("%v: %v", s, err)
		}
		cases = append(cases, testCase{s, out})
	}
	check(Schema{"type": "object"}, true)
	check(Object(map[string]Schema{"x": Str(), "a": Int()}, "x"), true)
	for _, child := range []Schema{
		Array(Str()), Object(map[string]Schema{"name": Str()}),
		Nullable(Int()), Enum("yes", nil),
		{"type": []string{"string", "null"}},
		Union(Int(), Str()), Array(Object(map[string]Schema{"x": Bool()}, "x")),
	} {
		check(Object(map[string]Schema{"field": child}, "field"), true)
	}
	for _, s := range []Schema{
		Str(), Dictionary(Num()),
		{"type": "object", "properties": 1},
		{"type": "object", "required": []string{"missing"}},
		{"type": "object", "required": "a"},
		{"type": "object", "additionalProperties": true},
	} {
		check(s, false)
	}
	for _, child := range []Schema{
		Literal("x"), Union(Null(), Array(Int())), Tuple(Int()), Union(),
		{},
		{"type": "string", "properties": Schema{}},
		{"anyOf": []any{false}},
	} {
		check(Object(map[string]Schema{"field": child}), false)
	}
	for _, key := range []string{
		"$ref", "$defs", "definitions", "allOf", "oneOf", "patternProperties", "dependentSchemas",
		"dependencies", "unevaluatedProperties", "propertyNames", "contains", "prefixItems", "not", "if", "then", "else",
	} {
		check(Object(map[string]Schema{"x": Str(Schema{key: true})}), false)
	}
	if os.Getenv("PI_TEST_PI_NPM") == "" {
		return
	}
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(
		t.Context(),
		"node",
		filepath.Join("..", "..", "..", "..", "benchmarks", "strict-schema.mjs"),
	)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	t.Log(string(out))
}
