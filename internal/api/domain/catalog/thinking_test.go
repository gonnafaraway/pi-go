package catalog

import "testing"

func TestClaudeLevels(t *testing.T) {
	for _, tc := range []struct{ id, level, want string }{
		{"claude-haiku-4-5", "max", "high"},
		{"claude-opus-4-7", "xhigh", "xhigh"},
		{"claude-opus-5-5", "minimal", "low"},
		{"unknown", "high", "off"},
	} {
		if got := ClampLevel(AnthropicLevels("anthropic", tc.id), tc.level); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
