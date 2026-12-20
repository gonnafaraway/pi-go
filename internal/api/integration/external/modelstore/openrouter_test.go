package modelstore

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRegionalAccountIsolation(t *testing.T) {
	dir := t.TempDir()
	store := Open(dir)
	const key = "region-fixture"
	us := NewRouterProfile(routerUS+"///", key)
	main := NewRouterProfile("", key)
	for _, base := range []string{
		"/", "http://us.openrouter.ai/api/v1", "https://us.openrouter.ai.other.invalid/api/v1",
		"https://us.openrouter.ai@other.invalid/api/v1", routerUS + "?url=other", routerUS + "#fragment",
		"https://other.openrouter.ai/api/v1", routerUS + "/../v1",
	} {
		if got := NewRouterProfile(base, key); got != (RouterProfile{}) {
			t.Fatalf("untrusted endpoint %q", base)
		}
	}
	store.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: req, Header: make(http.Header), StatusCode: 404, Body: http.NoBody}
		if req.URL.Host == "pi.dev" {
			if req.Header.Get("Authorization") != "" {
				t.Error("credential on public request")
			}
			return resp, nil
		}
		if req.URL.String() != routerUS+"/models/user" || req.Header.Get("Authorization") != "Bearer "+key {
			t.Error("unexpected regional request", req.URL)
		}
		resp.StatusCode = 200
		resp.Body = io.NopCloser(strings.NewReader(`{"data":[{"id":"local","context_length":4096}]}`))
		return resp, nil
	})
	if err := store.RefreshProfile(t.Context(), []string{"openrouter"}, RefreshOptions{OpenRouter: us}); err != nil {
		t.Fatal(err)
	}
	store = Open(dir)
	if models := store.OpenRouter(us); models == nil || models["local"].Context != 4096 {
		t.Fatal("missing regional data")
	}
	if store.OpenRouter(main) != nil || store.OpenRouter(NewRouterProfile(routerUS, "different")) != nil {
		t.Fatal("account crossed regional or credential boundary")
	}
}

func TestOpenRouterAccountRefresh(t *testing.T) {
	dir := t.TempDir()
	const key = "demo-api-key"
	const body = `{"data":[null,123,{},{"id":true},{"id":"chat","context_length":4096,
 "top_provider":{"context_length":8192,"max_completion_tokens":256},
 "pricing":{"prompt":"0.000002","completion":"0.000003","input_cache_read":"0.000000008","input_cache_write":"-1",
 "overrides":[{"min_prompt_tokens":100,"completion":"0.000005"},{"min_prompt_tokens":25,"utc_start":0},
 {"min_prompt_tokens":30,"utc_days":[]},{"min_prompt_tokens":20,"utc_end":0},{"completion":"1"}]}},
 {"id":"other","context_length":50,"top_provider":{"context_length":0,"max_completion_tokens":null}}]}`
	s := Open(dir)
	status := http.StatusOK
	data := body
	requests := 0
	s.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		r := &http.Response{
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("")),
			StatusCode: http.StatusNotFound,
			Request:    req,
		}
		if req.URL.Host == "pi.dev" {
			if req.Header.Get("Authorization") != "" {
				t.Error("credential sent to public catalog")
			}
			return r, nil
		}
		if req.URL.String() != routerBase+"/models/user" || req.Method != "GET" ||
			req.Header.Get("Authorization") != "Bearer "+key {
			t.Error("unexpected request to", req.URL)
		}
		requests++
		r.StatusCode = status
		r.Body = io.NopCloser(strings.NewReader(data))
		if status == http.StatusFound {
			r.Header.Set("Location", "https://openrouter.ai/other")
		}
		return r, nil
	})
	refresh := func() error {
		return s.RefreshProfile(
			t.Context(),
			[]string{"openrouter"},
			RefreshOptions{OpenRouter: NewRouterProfile("", key)},
		)
	}
	if err := refresh(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "models-store.pi-go.json"))
	if err != nil || bytes.Contains(raw, []byte(key)) {
		t.Fatal("cache missing or credential persisted", err)
	}
	again := Open(dir)
	if again.OpenRouter(NewRouterProfile("", "other")) != nil || again.OpenRouter(RouterProfile{}) != nil {
		t.Fatal("account leak")
	}
	models := again.OpenRouter(NewRouterProfile("", key))
	if models.Allows("openrouter", "blocked") || !models.Allows("other", "blocked") {
		t.Fatal("filter mismatch")
	}
	m, ok := models.Apply(catalog.Model{Provider: "openrouter", Type: "chat", ID: "chat"})
	if !ok || m.ContextWindow != 8192 || m.MaxTokens != 256 || m.Cost.Input != 2 || m.Cost.Output != 3 ||
		m.Cost.CacheRead != 0.008 ||
		m.Cost.CacheWrite != 0 ||
		len(m.Cost.Tiers) != 1 {
		t.Fatal(m)
	}
	tier := m.Cost.Tiers[0]
	if tier.Input != 2 || tier.Output != 5 || tier.InputTokensAbove != 100 {
		t.Fatal(tier)
	}
	other, ok := models.Apply(catalog.Model{Provider: "openrouter", Type: "chat", ID: "other", MaxTokens: 12})
	if !ok || other.ContextWindow != 50 || other.MaxTokens != 12 {
		t.Fatal(other)
	}
	for _, kind := range []string{"classifier", "image"} {
		if _, ok = models.Apply(catalog.Model{Provider: "openrouter", Type: kind, ID: "missing"}); !ok {
			t.Fatal(kind)
		}
	}
	for _, code := range []int{500, 302, 200} {
		status = code
		data = `{"data":null}`
		if err := refresh(); err == nil || s.OpenRouter(NewRouterProfile("", key)) == nil {
			t.Fatal("replaced good data on failure", code, err)
		}
	}
	for _, code := range []int{401, 403, 404} {
		status = 200
		data = `{"data":[]}`
		if err := refresh(); err != nil || s.OpenRouter(NewRouterProfile("", key)).Allows("openrouter", "chat") {
			t.Fatal("empty list ignored", err)
		}
		status = code
		if err := refresh(); err != nil || s.OpenRouter(NewRouterProfile("", key)) != nil {
			t.Fatal("public fallback failed", code, err)
		}
	}
	if requests != 10 {
		t.Fatal("personalization skipped or redirect followed", requests)
	}
}

func TestInvalidPricesUseFallback(t *testing.T) {
	for _, input := range []string{"NaN", "+Inf", "1e306", "-1", "", "invalid"} {
		if perMillion(input, 42) != 42 {
			t.Error(input)
		}
	}
}
