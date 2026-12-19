package schema

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCoercion(t *testing.T) {
	v, err := Compile(
		Object(
			map[string]Schema{
				"items":    Array(Object(map[string]Schema{"n": Int(), "ok": Bool()})),
				"optional": Str(),
				"nullable": Nullable(Str()),
			},
			"optional",
			"nullable",
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	const original = `{"items":{"n":"42","ok":"true"},"optional":null,"nullable":null}`
	data := json.RawMessage(original)
	out, err := v.Parse(data)
	if err != nil || string(out) != `{"items":[{"n":42,"ok":true}],"nullable":null}` || string(data) != original {
		t.Fatal(string(out), err)
	}
	if v.Check(map[string]any{"items": "no"}) {
		t.Fatal("strict check converted input")
	}
}

func TestIssueLocations(t *testing.T) {
	v, err := Compile(Object(map[string]Schema{"x/y": Str(), "a~b": Int()}))
	if err != nil {
		t.Fatal(err)
	}
	issues := v.Errors(map[string]any{"a~b": false, "bad": true})
	for _, path := range []string{"/x~1y", "/a~0b", "/bad"} {
		if !slices.ContainsFunc(issues, func(i Issue) bool { return i.Path == path }) {
			t.Fatal(path, issues)
		}
	}
}

func TestLocalReferences(t *testing.T) {
	v, err := Compile(
		Recursive(
			"https://example.invalid/list",
			func(self Schema) Schema { return Object(map[string]Schema{"n": Int(), "next": self}, "next") },
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := v.Parse(json.RawMessage(`{"n":"3","next":{"n":"4"}}`))
	if err != nil || !strings.Contains(string(got), `"n":4`) {
		t.Fatal(string(got), err)
	}
	if _, err = Compile(Schema{"$ref": "file:///never-read.json"}); err == nil {
		t.Fatal("external file reference accepted")
	}
}

func TestDraft7(t *testing.T) {
	v, err := Compile(
		Schema{
			"$schema":         "http://json-schema.org/draft-07/schema#",
			"type":            "array",
			"items":           []Schema{Int(), Bool()},
			"additionalItems": false,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	out, err := v.Parse(json.RawMessage(`["1","false"]`))
	if err != nil || string(out) != "[1,false]" {
		t.Fatal(string(out), err)
	}
}
