package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
)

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

func TestDirectEndpointUsesLongestProviderName(t *testing.T) {
	r := Registry{Custom: map[string]CustomProvider{"local": {}, "local/team": {}}}
	for _, tc := range []struct{ input, provider, id, level string }{
		{" local/team/model:high ", "local/team", "model", "high"},
		{"local/team/sub/model:free", "local/team", "sub/model:free", ""},
		{"local/other", "local", "other", ""},
		{"unknown/team/model", "", "unknown/team/model", ""},
	} {
		o := Options{Registry: r, Model: tc.input, BaseURL: "https://private.invalid/v1", Key: "direct"}
		level, err := o.resolveRequested()
		if err != nil || level != tc.level || o.Provider != tc.provider || o.Model != tc.id {
			t.Errorf("%q => %q/%q (%q), %v", tc.input, o.Provider, o.Model, level, err)
		}
	}
}
