package modelstore

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const radiusConfig = `{
 "baseUrl":"https://unexpected.invalid/v1",
 "models":[
 {"id":"chat-one","name":"One","reasoning":false,"input":["text","unknown"],"contextWindow":4096,"maxTokens":256,"cost":{"input":0.1},
 "headers":{"Authorization":"unexpected"},"baseUrl":"https://other.invalid","api":"openai-responses"},
 {"id":"incomplete","name":"Bad","input":[],"cost":{},"contextWindow":1}
 ],
 "decision":[{"id":"decide","name":"Decide","input":["text"],"contextWindow":2048,"cost":{}}],
 "images":[{"id":"paint","name":"Paint","input":["text"],"output":["image","video"],"cost":{}}]
}`

func TestRadiusReplacesCatalogAndBindsOrigin(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/config" ||
			r.Header.Get("Authorization") != "Bearer fixture-secret" ||
			r.Header.Get("Accept") != "application/json" ||
			r.Header.Get("If-None-Match") != "" {
			t.Error("unexpected gateway request")
		}
		switch hits.Add(1) {
		case 1:
			_, _ = io.WriteString(w, radiusConfig)
		case 2:
			http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
		case 3:
			_, _ = io.WriteString(w, `{"baseUrl":"bad","models":[{}]}`)
		default:
			_, _ = io.WriteString(w, `{"baseUrl":"https://server.invalid","models":[]}`)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	store := Open(dir)
	opts := RefreshOptions{
		Radius: RadiusProfile{
			Origin: server.URL,
			Token:  func(context.Context) (string, error) { return "fixture-secret", nil },
		},
	}
	refresh := func() error { return store.RefreshProfile(t.Context(), []string{"radius"}, opts) }
	if err := refresh(); err != nil {
		t.Fatal(err)
	}
	prior := Open(dir)
	models, ok := prior.Radius(server.URL)
	if !ok || len(models) != 3 || models[0].ID != "chat-one" || models[0].API != "pi-messages" ||
		models[0].BaseURL != "" || models[0].Headers != nil || len(models[0].Input) != 1 || models[0].ContextWindow != 4096 ||
		models[1].API != "pi-decision" || models[2].API != "pi-image" || len(models[2].Output) != 1 {
		t.Fatal("wrong gateway models", models)
	}
	if _, ok := prior.Radius("https://other.invalid"); ok || len(prior.Snapshot()) != 0 {
		t.Fatal("exposed another gateway's catalog")
	}
	cached, err := os.ReadFile(filepath.Join(dir, "models-store.pi-go.json"))
	if err != nil || strings.Contains(string(cached), "fixture-secret") ||
		strings.Contains(string(cached), "unexpected.invalid") {
		t.Fatal("stored a key or untrusted route")
	}
	for _, want := range []int32{2, 3} {
		if err := refresh(); err == nil || hits.Load() != want {
			t.Fatal("did not reject redirect or malformed catalog", err)
		}
		if rows, ok := Open(dir).Radius(server.URL); !ok || len(rows) != 3 {
			t.Fatal("lost cache after failure")
		}
	}
	if err := refresh(); err != nil {
		t.Fatal(err)
	}
	if rows, ok := Open(dir).Radius(server.URL); !ok || len(rows) != 0 {
		t.Fatal("empty catalog ignored")
	}
	if rows, ok := prior.Radius(server.URL); !ok || len(rows) != 3 {
		t.Fatal("modified an earlier snapshot")
	}
}

func TestRadiusSkipsUnauthenticatedRefresh(t *testing.T) {
	store := Open(t.TempDir())
	for _, profile := range []RadiusProfile{{}, {Origin: "https://team.invalid"}, {Origin: "http://example.invalid", Key: "unused"}} {
		if err := store.RefreshProfile(t.Context(), []string{"radius"}, RefreshOptions{Radius: profile}); err == nil {
			t.Fatal("accepted invalid profile")
		}
	}
}
