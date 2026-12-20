package env

import (
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestModelReferenceSelection(t *testing.T) {
	pool := modelPool{
		reference("direct", "sonnet-4-5", "Claude Sonnet", 0),
		reference("direct", "sonnet-4-5-20250929", "", 0),
		reference("direct", "exact", "", 0),
		reference("gateway", "direct/exact", "", 0),
		reference("gateway", "direct/future", "", 0),
		reference("gateway", "shared", "", 0),
		reference("other", "shared", "", 0),
		reference("other", "other/free", "", 0),
		reference("other", "zz:free", "", 0),
		reference("local=http://host:111", "team/Q4:BF16", "", 0),
		reference("local", "preset-27b", "", 0),
		reference("local", "zz-draft-27b", "", 3),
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
			got = append(got, m.provider+"/"+m.id)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q with %v: got %v, want %v", tc.text, tc.usable, got, tc.want)
		}
	}
}

func TestModelPatterns(t *testing.T) {
	reg := Registry{Custom: map[string]CustomProvider{
		"lab": {
			BaseURL: "https://lab.invalid",
			Models: []catalog.Model{
				{ID: "bracket[1m]"},
				{ID: "bracket1"},
				{ID: "team/m"},
				{ID: "duo"},
				{ID: "code:high"},
			},
		},
		"lab2": {BaseURL: "https://other.invalid", Models: []catalog.Model{{ID: "duo"}}},
	}}
	var warnings strings.Builder
	o := Options{
		Registry: reg,
		Patterns: "LAB/bracket[1m]:high,duo:invalid,missing-xyz,lab/team/*:low,lab/code:high,duo:medium",
	}
	if err := o.resolveScope(&warnings); err != nil {
		t.Fatal(err)
	}
	want := []catalog.Selection{
		{Provider: "lab", ID: "bracket[1m]", Thinking: "high"},
		{Provider: "lab", ID: "duo", Thinking: ""},
		{Provider: "lab2", ID: "duo", Thinking: ""},
		{Provider: "lab", ID: "team/m", Thinking: "low"},
		{Provider: "lab", ID: "code:high", Thinking: ""},
	}
	if !slices.Equal(o.Scope, want) {
		t.Fatalf("got %v, want %v", o.Scope, want)
	}
	for _, part := range []string{"Invalid thinking level", "No models match pattern", "matches several providers: lab, lab2"} {
		if !strings.Contains(warnings.String(), part) {
			t.Errorf("missing %q: %s", part, warnings.String())
		}
	}
}

func TestRequestedModel(t *testing.T) {
	r := Registry{Custom: map[string]CustomProvider{
		"my-lab": {
			BaseURL: "https://lab.invalid",
			Models:  []catalog.Model{{ID: "shared-fixture"}, {ID: "known:high"}, {ID: "team/exact"}},
		},
		"my-gateway": {
			Models: []catalog.Model{{ID: "shared-fixture"}, {ID: "my-lab/team/exact"}, {ID: "my-lab/future"}},
		},
	}}
	for _, tc := range []struct {
		provider, text, key string
		explicit            bool
		want                catalog.Selection
		ambiguous           bool
	}{
		{"", "shared-fixture:high", "", false, catalog.Selection{Provider: "my-lab", ID: "shared-fixture", Thinking: "high"}, false},
		{"", "shared-fixture", "inline", false, catalog.Selection{}, true},
		{"", "my-lab/future", "inline", false, catalog.Selection{Provider: "my-lab", ID: "future", Thinking: ""}, false},
		{"my-lab", "MY-LAB/team/exact", "inline", false, catalog.Selection{Provider: "my-lab", ID: "team/exact", Thinking: ""}, false},
		{"", "my-lab/known:high", "", false, catalog.Selection{Provider: "my-lab", ID: "known:high", Thinking: ""}, false},
		{"my-lab", "custom:low", "", true, catalog.Selection{Provider: "my-lab", ID: "custom:low", Thinking: ""}, false},
		{"", "my-lab/custom:low", "", false, catalog.Selection{Provider: "my-lab", ID: "custom", Thinking: "low"}, false},
		{"my-lab", "custom:invalid", "", false, catalog.Selection{Provider: "my-lab", ID: "custom:invalid", Thinking: ""}, false},
	} {
		o := Options{Provider: tc.provider, Model: tc.text, Key: tc.key, ExplicitThinking: tc.explicit, Registry: r}
		level, err := o.resolveRequested()
		if tc.ambiguous {
			if err == nil || !strings.Contains(err.Error(), "ambiguous") {
				t.Errorf("expected ambiguity for %s, got %v", tc.text, err)
			}
			continue
		}
		got := catalog.Selection{Provider: o.Provider, ID: o.Model, Thinking: level}
		if err != nil || got != tc.want {
			t.Errorf("%q: got %v, %v, want %v", tc.text, got, err, tc.want)
		}
	}
}
