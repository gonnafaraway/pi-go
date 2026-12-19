package catalog

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestTieredRates(t *testing.T) {
	rate := 20.0
	model := Model{Cost: Pricing{Cost: agent.Cost{Input: 1}, ImageOutput: &rate, Tiers: []Tier{
		{InputTokensAbove: 100, Cost: agent.Cost{Input: 4, Output: 8, CacheWrite: 5}},
		{InputTokensAbove: 50, Cost: agent.Cost{Input: 2}},
	}}}
	if got := model.Estimate(agent.Usage{Input: 100}); got.Input != 200.0/1e6 {
		t.Fatal(got)
	}
	split := 3
	got := model.Estimate(
		agent.Usage{Input: 80, CacheRead: 10, CacheWrite: 11, CacheWrite1h: 3, Output: 10, ImageOutput: &split},
	)
	if got.Input != 320.0/1e6 || got.CacheWrite != 64.0/1e6 || got.Output != 116.0/1e6 {
		t.Fatal(got)
	}
	if got := model.Estimate(agent.Usage{Output: 10}); got.Output != 200.0/1e6 {
		t.Fatal(got)
	}
}

func TestCatalogReturnsIndependentRates(t *testing.T) {
	m, ok := Lookup("anthropic", "claude-haiku-5-5")
	if !ok || len(m.Cost.Tiers) == 0 {
		t.Fatal("missing pricing tiers")
	}
	m.Cost.Tiers[0].Input = -1
	other, _ := Lookup(m.Provider, m.ID)
	if other.Cost.Tiers[0].Input < 0 {
		t.Fatal("mutated shared catalog")
	}
}
