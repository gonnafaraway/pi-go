package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/integration/local/roam"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
	"github.com/gonnafaraway/pi-go/internal/service/inference"
)

type browser struct {
	url, token string
}

func (b browser) request(t *testing.T, method, path, body string, want int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, b.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", b.url)
	req.Header.Set("Content-Type", "application/json")
	if b.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s %s: got %d, want %d, %v", method, path, resp.StatusCode, want, err)
	}
	return string(data)
}

func connectWindow(t *testing.T, dir string, legacy bool) browser {
	t.Helper()
	server, closeHost, err := embeddedHost(t.Context(), dir, "example", legacy, testFactory())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeHost(); err != nil {
			t.Error(err)
		}
	})
	origin, err := server.Origin(t.Context())
	if err != nil || !strings.HasPrefix(origin, "http://127.0.0.1:") {
		t.Fatal(origin, err)
	}
	b := browser{url: origin}
	prefix := "/_pi-roam"
	if legacy {
		prefix = "/_p4"
	}
	b.request(t, "GET", prefix+"/signed-in", "", 401)
	b.request(t, "GET", "/api/history", "", 401)
	b.request(t, "GET", "/api/sessions", "", 401)
	b.request(t, "GET", "/api/models", "", 401)
	b.request(t, "POST", "/api/resume", "{}", 401)
	b.request(t, "POST", "/api/prompt", `{"prompt":"denied"}`, 401)
	link, err := server.OwnerLink(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := prefix + "/sign-in/owner/"
	token, ok := strings.CutPrefix(link, origin+path+"#")
	if !ok {
		t.Fatal("unexpected owner path")
	}
	payload := fmt.Sprintf(`{"token":%q}`, token)
	raw := b.request(t, "POST", path, payload, 200)
	var session struct{ Token string }
	if json.Unmarshal([]byte(raw), &session) != nil || session.Token == "" {
		t.Fatal("missing login")
	}
	b.token = session.Token
	b.request(t, "POST", path, payload, 403)
	b.request(t, "GET", prefix+"/signed-in", "", 200)
	return b
}

func TestEmbeddedWorkspace(t *testing.T) {
	t.Chdir(t.TempDir())
	profile := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", profile)
	t.Setenv("PI_PROVIDER", "fixture")
	t.Setenv("PI_MODEL", "demo")
	t.Setenv("PI_API_KEY", "")
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools    []any
			Messages []struct{ Content any }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			t.Error("empty prompt")
			http.Error(w, "invalid", 400)
			return
		}
		last := fmt.Sprint(body.Messages[len(body.Messages)-1].Content)
		if (len(body.Tools) > 0) != strings.Contains(last, "use tools") {
			t.Errorf("tool policy mismatch: %d tools on %s", len(body.Tools), last)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer fixture.Close()
	config := fmt.Sprintf(
		`{"providers":{"fixture":{"api":"openai-completions","apiKey":"test-key","baseUrl":"%s/v1","models":[{"id":"demo"}]}}}`,
		fixture.URL,
	)
	if err := os.WriteFile(filepath.Join(profile, "models.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Run("first", func(t *testing.T) {
		b := connectWindow(t, dir, false)
		if _, stop, err := embeddedHost(t.Context(), dir, "example", false, testFactory()); err == nil {
			_ = stop()
			t.Fatal("two windows writing the same log")
		}
		if html := b.request(t, "GET", "/", "", 200); !strings.Contains(html, "Pi · Workspace") {
			t.Fatal("missing UI")
		}
		models := b.request(t, "GET", "/api/models", "", 200)
		if !strings.Contains(models, "fixture/demo") || strings.Contains(models, "test-key") ||
			strings.Contains(models, fixture.URL) {
			t.Fatal("unexpected catalog or credential exposure")
		}
		b.request(t, "GET", "/desktop.js", "", 200)
		b.request(t, "GET", "/desktop.css", "", 200)
		b.request(t, "POST", "/api/prompt", `{"prompt":""}`, 400)
		b.request(t, "POST", "/api/prompt", `{"prompt":"hi","apiKey":"blocked"}`, 400)
		for _, prompt := range []string{`{"prompt":"first message","model":"fixture/demo"}`, `{"prompt":"use tools","tools":true}`} {
			response := b.request(t, "POST", "/api/prompt", prompt, 200)
			if !strings.Contains(response, "Hello") || !strings.Contains(response, `"kind":"done"`) {
				t.Fatal(response)
			}
		}
	})
	t.Run("reopen", func(t *testing.T) {
		b := connectWindow(t, dir, false)
		data := b.request(t, "GET", "/api/history", "", 200)
		if !strings.Contains(data, "first message") || strings.Count(data, "Hello") != 2 {
			t.Fatal(data)
		}
		b.request(t, "POST", "/api/new", "{}", 204)
		if strings.Contains(b.request(t, "GET", "/api/history", "", 200), "Hello") {
			t.Fatal("old session still visible")
		}
		var index struct {
			Active   string
			Sessions []struct {
				ID, Title string
				Count     int
			}
		}
		raw := b.request(t, "GET", "/api/sessions", "", 200)
		if json.Unmarshal([]byte(raw), &index) != nil || len(index.Sessions) != 1 || strings.Contains(raw, ".jsonl") {
			t.Fatal(raw)
		}
		first := index.Sessions[0]
		if first.ID == index.Active || first.Title != "first message" || first.Count != 4 {
			t.Fatal(index)
		}
		b.request(t, "POST", "/api/resume", `{"path":"other.jsonl"}`, 400)
		b.request(t, "POST", "/api/resume", `{"id":""}`, 400)
		for _, bad := range []string{"../other.jsonl", first.ID[:8], "missing"} {
			b.request(t, "POST", "/api/resume", fmt.Sprintf(`{"id":%q}`, bad), 404)
		}
		if strings.Contains(b.request(t, "GET", "/api/history", "", 200), "Hello") {
			t.Fatal("failed selection mutated current chat")
		}
		b.request(t, "POST", "/api/resume", fmt.Sprintf(`{"id":%q}`, first.ID), 204)
		if strings.Count(b.request(t, "GET", "/api/history", "", 200), "Hello") != 2 {
			t.Fatal("did not restore both turns")
		}
	})
}

func TestEmbeddedOrigin(t *testing.T) {
	b := connectWindow(t, t.TempDir(), true)
	for _, host := range []string{"", "wrong.example"} {
		req, err := http.NewRequestWithContext(t.Context(), "POST", b.url+"/api/new", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+b.token)
		req.Header.Set("Origin", "https://unrelated.example")
		if host != "" {
			req.Host = host
			req.Header.Set("Origin", b.url)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Fatalf("untrusted request accepted: %d", resp.StatusCode)
		}
	}
}

func TestLocalServerLifecycle(t *testing.T) {
	profile := t.TempDir()
	t.Setenv("APPDATA", profile)
	t.Setenv("XDG_CONFIG_HOME", profile)
	t.Setenv("HOME", profile)
	c := roam.Client{Dir: t.TempDir()}
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		host, closeHost, err := openHost(ctx, c, "test", testFactory())
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		origin, err := host.Origin(ctx)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if err := closeHost(); err != nil {
			cancel()
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", origin, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		cancel()
		if err == nil {
			_ = resp.Body.Close()
			t.Fatal("listener survived window shutdown")
		}
	}
}

func TestRunningRoamKeepsControl(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c := roam.Client{Dir: dir}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	server := roam.Server{Status: func(context.Context) roam.Status {
		return roam.Status{Kind: "running", Port: 3101, Version: "example", StartedAt: 1}
	}}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, dir) }()
	for {
		if _, err := c.Status(ctx); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
	host, closeHost, err := openHost(ctx, c, "unused", testFactory())
	if err != nil {
		t.Fatal(err)
	}
	if origin, err := host.Origin(ctx); err != nil || origin != "http://127.0.0.1:3101" {
		t.Fatal(origin, err)
	}
	if err := closeHost(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Status(ctx); err != nil {
		t.Fatal("window stopped external server", err)
	}
	cancel()
	<-done
}

func testFactory() coding.Factory {
	return coding.Factory{NewClient: inference.NewClient, OpenLog: session.OpenSelected}
}
