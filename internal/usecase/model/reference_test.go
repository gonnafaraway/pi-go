package model

import (
	"slices"
	"testing"
)

func TestModelReferenceSelection(t *testing.T) {
	pool := Pool{
		NewRef("direct", "sonnet-4-5", "Claude Sonnet", 0),
		NewRef("direct", "sonnet-4-5-20250929", "", 0),
		NewRef("direct", "exact", "", 0),
		NewRef("gateway", "direct/exact", "", 0),
		NewRef("gateway", "direct/future", "", 0),
		NewRef("gateway", "shared", "", 0),
		NewRef("other", "shared", "", 0),
		NewRef("other", "other/free", "", 0),
		NewRef("other", "zz:free", "", 0),
		NewRef("local=http://host:111", "team/Q4:BF16", "", 0),
		NewRef("local", "preset-27b", "", 0),
		NewRef("local", "zz-draft-27b", "", 3),
	}
	for _, tc := range []struct {
		text   string
		usable []string
		want   []string
	}{
		{"SONNET", nil, []string{"direct/sonnet-4-5"}},
		{"direct/claude", nil, []string{"direct/sonnet-4-5"}},
		{"direct/exact", []string{"direct", "gateway"}, []string{"direct/exact"}},
		{"direct/exact", []string{"gateway"}, []string{"gateway/direct/exact"}},
		{"direct/exact", nil, []string{"direct/exact"}},
		{"direct/future", []string{"gateway"}, []string{"gateway/direct/future"}},
		{"shared", nil, []string{"gateway/shared", "other/shared"}},
		{"shared", []string{"other"}, []string{"other/shared"}},
		{"other/free", nil, []string{"other/other/free"}},
		{"local=http://host:111/team/Q4:BF16", nil, []string{"local=http://host:111/team/Q4:BF16"}},
		{"local/27b", nil, []string{"local/preset-27b"}},
		{"shared:unknown", nil, nil},
	} {
		matches := pool.lookup(tc.text, true, func(p string) bool { return slices.Contains(tc.usable, p) })
		var got []string
		for _, m := range matches {
			got = append(got, m.Provider+"/"+m.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q with %v: got %v, want %v", tc.text, tc.usable, got, tc.want)
		}
	}
}
