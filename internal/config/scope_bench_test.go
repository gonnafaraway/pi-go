package config

import (
	"io"
	"testing"
)

func BenchmarkModelScope(b *testing.B) {
	reg := Registry{keys: make(map[string]credential)}
	for name := range providerPresets {
		c := credential{}
		c.Type, c.Key = "api_key", "fixture"
		reg.keys[name] = c
	}
	const patterns = "openai/gpt-*:low,anthropic/claude-*:high,google/gemini-*,openrouter/**,mistral/**,xai/**,groq/**,deepseek/**"
	first := Options{Registry: reg, Patterns: patterns}
	if err := first.resolveScope(io.Discard); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		o := Options{Registry: reg, Patterns: patterns}
		if err := o.resolveScope(io.Discard); err != nil || len(o.Scope) != len(first.Scope) || len(o.Scope) < 100 {
			b.Fatalf("scope %d: %v", len(o.Scope), err)
		}
	}
	b.ReportMetric(float64(len(first.Scope)), "models/op")
}
