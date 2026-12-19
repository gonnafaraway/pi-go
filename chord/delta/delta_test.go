package delta

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestUpstreamBatches(t *testing.T) {
	// Generated with encoder, decoder and applyImmutable from pi b26feb7.
	data, err := os.ReadFile("upstream.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture []struct {
		Batch, Wire Batch
		State       any
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var encoder Encoder
	var decoder Decoder
	var value any
	for i, test := range fixture {
		wire, err := encoder.Encode(test.Batch)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(wire)
		want, _ := json.Marshal(test.Wire)
		if string(got) != string(want) {
			t.Fatal(i, string(got), string(want))
		}
		batch, err := decoder.Decode(test.Wire)
		if err != nil || !reflect.DeepEqual(batch, test.Batch) {
			t.Fatal(i, batch, err)
		}
		before, _ := json.Marshal(value)
		next, err := Apply(value, batch)
		if err != nil || !reflect.DeepEqual(next, test.State) {
			t.Fatal(i, next, err)
		}
		after, _ := json.Marshal(value)
		if string(before) != string(after) {
			t.Fatal("base changed")
		}
		value = next
	}
	if _, err = decoder.Decode(Batch{{"a", 0, "unknown"}}); err == nil {
		t.Fatal("dictionary survived replacement")
	}
}

func TestDraftAndStaleAdoption(t *testing.T) {
	tracker, err := Track(map[string]any{"text": "a", "items": []any{1, 2}, "old": 1})
	if err != nil {
		t.Fatal(err)
	}
	edit := func(v any) (any, error) {
		m := v.(map[string]any)
		delete(m, "old")
		m["text"] = "abc"
		m["items"] = []any{1, 5, 2}
		m["new"] = true
		return m, nil
	}
	p, err := tracker.Prepare(edit)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tracker.Prepare(edit)
	if err != nil {
		t.Fatal(err)
	}
	if err = tracker.Adopt(p); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(tracker.Adopt(other), ErrStale) {
		t.Fatal("stale revision accepted")
	}
	replica, err := Apply(p.Base, p.Ops)
	if err != nil || !reflect.DeepEqual(replica, tracker.Value()) {
		t.Fatal(replica, err)
	}
}

func TestRejectUnsafePaths(t *testing.T) {
	for _, wire := range []Batch{{{"d"}}, {{"s", []any{"constructor"}, 1}}, {{"#", 0, []any{"__proto__"}}}, {{"m", []any{}, []any{0, 0}}}, {{"t", []any{"name"}, -1}}} {
		if _, err := new(Decoder).Decode(wire); err == nil {
			t.Fatal(wire)
		}
	}
}

func FuzzDiffRoundTrip(f *testing.F) {
	f.Add(`{"x":[],"nested":{"a":1}}`, `{"y":true,"nested":{"a":2}}`)
	f.Add(`["a",42]`, `[]`)
	f.Fuzz(func(t *testing.T, left, right string) {
		var a, b any
		if json.Unmarshal([]byte(left), &a) != nil || json.Unmarshal([]byte(right), &b) != nil {
			return
		}
		ops := Diff(a, b)
		got, err := Apply(a, ops)
		if err != nil || !reflect.DeepEqual(got, b) {
			t.Fatal(got, err, ops)
		}
	})
}
