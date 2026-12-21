package env

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func overrideProfile(t *testing.T, provider string, config any) Registry {
	t.Helper()
	dir := t.TempDir()
	raw, err := json.Marshal(map[string]any{"providers": map[string]any{provider: config}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestModelOverrides(t *testing.T) {
	type obj = map[string]any
	patches := obj{
		"off":     obj{"reasoning": false, "maxTokens": 4096},
		"name":    obj{"name": "Profile alias", "input": []string{"text", "image"}},
		"limit":   obj{"contextWindow": 102400},
		"price":   obj{"cost": obj{"output": 0, "cacheWrite": 9}},
		"reason":  obj{"thinkingLevelMap": obj{"high": nil, "max": "xhigh"}},
		"compat":  obj{"compat": obj{"supportsStrictMode": false, "thinkingTokenBudgetField": "thinking_budget"}},
		"headers": obj{"headers": obj{"X-Test": "override", "X-Key": "$TEST_PROFILE_KEY"}},
		"missing": obj{"name": "not installed"},
	}
	var entries []obj
	for _, id := range []string{"off", "name", "limit", "price", "reason", "compat", "headers", "unchanged"} {
		entries = append(entries, obj{
			"id": id, "name": "Original " + id, "input": []string{"text"}, "reasoning": true,
			"thinkingLevelMap": obj{"low": "low", "high": "high"},
			"contextWindow":    32000, "maxTokens": 8000,
			"cost":    obj{"input": 1, "output": 2, "cacheRead": 3, "cacheWrite": 4},
			"compat":  obj{"supportsUsageInStreaming": false},
			"headers": obj{"X-Test": "model"},
		})
	}
	config := obj{
		"baseUrl": "https://example.test/v1", "api": "openai-completions",
		"headers": obj{"X-Test": "provider", "X-Provider": "keep"},
		"compat":  obj{"supportsStrictMode": true, "supportsUsageInStreaming": true},
		"models":  entries, "modelOverrides": patches,
	}
	t.Setenv("TEST_PROFILE_KEY", "request-only")
	r := overrideProfile(t, "local", config)
	rows := slices.Collect(r.ChatModels("local"))
	if len(rows) != 8 {
		t.Fatal(len(rows))
	}
	for _, m := range rows {
		got, ok := r.LookupChat("local", m.ID)
		if !ok || got.API != m.API || got.MaxTokens != m.MaxTokens || got.ContextWindow != m.ContextWindow ||
			got.Name != m.Name ||
			!reflect.DeepEqual(got.Compat, m.Compat) ||
			len(m.Headers) != 0 ||
			len(got.Headers) != 0 {
			t.Fatal(m, got)
		}
	}
	if _, ok := r.LookupChat("local", "missing"); ok {
		t.Fatal("override invented a model")
	}
	if rows[0].Reasoning || rows[0].MaxTokens != 4096 || rows[1].Name != "Profile alias" ||
		rows[2].ContextWindow != 102400 {
		t.Fatal(rows)
	}
	if c := rows[3].Cost; c.Input != 1 || c.Output != 0 || c.CacheRead != 3 || c.CacheWrite != 9 {
		t.Fatal(c)
	}
	if m := rows[4].ThinkingLevelMap; m["high"] != nil || *m["low"] != "low" || *m["max"] != "xhigh" {
		t.Fatal(m)
	}
	if c := rows[5].Compat; *c.StreamUsage || *c.StrictMode || c.ThinkingTokenBudgetField != "thinking_budget" {
		t.Fatal(c)
	}
	endpoint, err := r.Resolve("local", "headers", "")
	if err != nil || endpoint.Headers["X-Test"] != "override" || endpoint.Headers["X-Key"] != "request-only" ||
		endpoint.Headers["X-Provider"] != "keep" {
		t.Fatal(err, endpoint.Headers)
	}
	other, err := r.Resolve("local", "unchanged", "")
	if err != nil || other.Headers["X-Key"] != "" || other.Headers["X-Test"] != "model" {
		t.Fatal(other.Headers, err)
	}
	pool, err := r.modelPool(func(p string) bool { return p == "local" })
	if err != nil || len(pool.partial("profile alias", "local")) != 1 {
		t.Fatal(err)
	}
	if os.Getenv("PI_TEST_PI_NPM") != "" {
		raw, err := json.Marshal(obj{"config": config, "actual": rows})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(
			t.Context(),
			"node",
			filepath.Join("..", "..", "..", "benchmarks", "model-overrides.mjs"),
		)
		cmd.Stdin = bytes.NewReader(raw)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		t.Log(string(out))
	}
}

func TestBuiltinAndExtensionOverrides(t *testing.T) {
	const id = "claude-haiku-4-5"
	const provider = "anthropic"
	base, ok := catalog.Lookup(provider, id)
	if !ok {
		t.Fatal(id)
	}
	r := overrideProfile(t, provider, json.RawMessage(`{"modelOverrides":{"claude-haiku-4-5":{
  "name":"New title","contextWindow":16000,"maxTokens":10000,
  "api":"other","baseUrl":"https://unused.invalid","id":"other","provider":"other",
  "inputLimits":{"images":{"resize":{"maxHeight":456}}}
 }}}`))
	check := func() {
		t.Helper()
		m, ok := r.LookupChat(provider, id)
		if !ok || m.Name != "New title" || m.InputLimits.Images.Resize.MaxHeight != 456 || m.ContextWindow != 16000 ||
			m.MaxTokens != 10000 ||
			m.API != base.API ||
			m.Provider != provider ||
			m.ID != id ||
			m.BaseURL == "https://unused.invalid" {
			t.Fatal(m)
		}
		list, err := r.SearchChats("New title")
		if err != nil || len(list) != 1 || list[0].ID != id {
			t.Fatal(list, err)
		}
	}
	check()
	if err := r.RegisterProviders(
		[]catalog.Registration{
			{
				ID:     provider,
				Models: []catalog.Model{{ID: id, Name: "From extension", API: base.API, ContextWindow: 2048}},
			},
		},
	); err != nil {
		t.Fatal(err)
	}
	check()
	again, _ := catalog.Lookup(provider, id)
	if !reflect.DeepEqual(again, base) {
		t.Fatal("modified shared defaults")
	}
}
