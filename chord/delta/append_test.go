package delta

import (
	"errors"
	"reflect"
	"testing"
)

func TestAppendRun(t *testing.T) {
	base := map[string]any{"a": "base", "b": "second"}
	ops := Batch{
		{"a", []any{"a"}, "1"},
		{"a", []any{"a"}, "🌍"},
		{"a", []any{"b"}, "2"},
		{"s", []any{"a"}, "reset"},
		{"a", []any{"a"}, "!"},
	}
	got, err := Apply(base, ops)
	if err != nil || !reflect.DeepEqual(got, map[string]any{"a": "reset!", "b": "second2"}) || base["a"] != "base" ||
		ops[0][2] != "1" {
		t.Fatal(got, err)
	}
	got, err = Apply(base, ops[:2])
	if err != nil || got.(map[string]any)["a"] != "base1🌍" {
		t.Fatal(got, err)
	}
	for _, bad := range []Op{{"a", []any{"a"}, true}, {"a", []any{[]int{1}}, "unsafe"}, {"a", []any{"a"}}} {
		_, err = Apply(base, Batch{ops[0], bad})
		if !errors.Is(err, ErrShape) && !errors.Is(err, ErrPath) {
			t.Fatal(err)
		}
	}
}
