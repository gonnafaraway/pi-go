package modelstore

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRemoteCatalogLifecycle(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/models/providers/openai" || r.URL.Query().Get("types") != "chat,image,classifier" ||
			r.Header.Get("Authorization") != "" {
			t.Error(r.URL)
		}
		switch count.Add(1) {
		case 1:
			w.Header().Set("Last-Modified", time.UnixMilli(bundledAt).Add(time.Hour).UTC().Format(http.TimeFormat))
			w.Header().Set("ETag", `"v1"`)
			_, _ = fmt.Fprint(
				w,
				`{"models":[{"id":"sample","name":"old"},{"id":"sample","provider":"evil","baseUrl":"https://invalid.invalid","headers":{"X-Key":"unsafe"},"name":"latest"},{"type":"image","id":"sample"},{"type":"other","id":"ignored"}]}`,
			)
		case 2:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("missing validator")
			}
			w.WriteHeader(http.StatusNotModified)
		case 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 4:
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	store := Open(dir)
	store.base = server.URL
	refresh := func() error { return store.Refresh(t.Context(), []string{"openai", "openai"}) }
	if err := refresh(); err != nil {
		t.Fatal(err)
	}
	store = Open(dir)
	store.base = server.URL
	if err := refresh(); err != nil || count.Load() != 1 {
		t.Fatal("cache should still be fresh", err)
	}
	m, ok := store.Lookup("openai", "chat", "sample")
	if !ok || m.Provider != "openai" || m.Name != "latest" || m.BaseURL != "" || m.Headers != nil ||
		len(store.Snapshot()["openai"]) != 2 {
		t.Fatal(m)
	}
	expire := func() { v := store.entries["openai"]; v.CheckedAt = 0; store.entries["openai"] = v }
	if err := store.RefreshNow(t.Context(), []string{"openai"}); err != nil || count.Load() != 2 {
		t.Fatal(err)
	}
	expire()
	if err := refresh(); err == nil {
		t.Fatal("transient error ignored")
	}
	if _, ok := Open(dir).Lookup("openai", "image", "sample"); !ok {
		t.Fatal("temporary failure lost stored models")
	}
	if err := refresh(); err != nil || len(store.Snapshot()) != 0 || count.Load() != 4 {
		t.Fatal("missing catalog must remove stale entries", err)
	}
}

func TestRemoteCatalogShapes(t *testing.T) {
	for _, body := range []string{`[{"id":"a"}]`, `{"models":[{"id":"a"}]}`, `{"a":{"id":"a"}}`} {
		rows, err := parse("p", []byte(body))
		if err != nil || len(rows) != 1 || rows[0].Type != "chat" || rows[0].Provider != "p" {
			t.Fatal(rows, err)
		}
	}
	for _, body := range []string{`null`, `{"models":false}`, `[{"id":"\u001b[33m"}]`, `[{"type":"unknown","id":"a"}]`} {
		if _, err := parse("p", []byte(body)); err == nil {
			t.Fatal(body)
		}
	}
}

func TestSeparateWritersAndCancellation(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Last-Modified", time.UnixMilli(bundledAt).Add(time.Hour).UTC().Format(http.TimeFormat))
		_, _ = fmt.Fprint(w, `[{"id":"ok"}]`)
	}))
	defer server.Close()
	var wg sync.WaitGroup
	for _, p := range []string{"google", "openai"} {
		store := Open(dir)
		store.base = server.URL
		wg.Go(func() {
			if err := store.Refresh(t.Context(), []string{p}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(Open(dir).Snapshot()) != 2 {
		t.Fatal("one writer overwrote the other")
	}
	other := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Open(other).Refresh(ctx, []string{"openai"}); err == nil {
		t.Fatal("missing cancellation")
	}
	if _, err := os.Stat(filepath.Join(other, "models-store.pi-go.json")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
