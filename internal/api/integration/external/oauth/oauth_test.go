package oauth

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestRefreshSerializesAndPreservesOtherCredentials(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	data := `{"other":{"type":"oauth","sensitiveField":"retained"},"kimi-coding":{"type":"oauth","access":"expired","refresh":"old","expires":1}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.FormValue("refresh_token") != "old" || r.FormValue("grant_type") != "refresh_token" {
			t.Error("wrong refresh form")
		}
		_, _ = io.WriteString(w, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer server.Close()
	store := Store{Dir: dir, client: &client{http: server.Client(), kimi: server.URL}}
	if _, err := store.Token(t.Context(), "kimi-coding", 0, false); err == nil {
		t.Fatal("expired token accepted")
	}
	results := make(chan error, 4)
	for range 4 {
		go func() {
			value, err := store.Token(t.Context(), "kimi-coding", time.Minute, true)
			if err == nil && value != "new" {
				err = fmt.Errorf("wrong token")
			}
			results <- err
		}()
	}
	for range 4 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "retained") || !strings.Contains(string(raw), "rotated") ||
		requests.Load() != 1 {
		t.Fatal("lost credential or repeated refresh", err, requests.Load())
	}
}

func TestBrowserCallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	challenges := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["code"] != "example" ||
			oauth2.S256ChallengeFromVerifier(body["code_verifier"]) != <-challenges {
			t.Error("wrong PKCE exchange")
		}
		_, _ = io.WriteString(w, `{"key":"sample"}`)
	}))
	defer server.Close()
	store := Store{Dir: t.TempDir(), client: &client{http: server.Client(), router: server.URL}}
	rd, wr := io.Pipe()
	defer func() { _ = rd.Close() }()
	done := make(chan error, 1)
	go func() { done <- store.Login(ctx, "openrouter", wr); _ = wr.Close() }()
	line, err := bufio.NewReader(rd).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	auth, err := url.Parse(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	challenges <- auth.Query().Get("code_challenge")
	callback := auth.Query().Get("callback_url")
	req, err := http.NewRequestWithContext(ctx, "GET", callback+"?code=example", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	key, err := store.Token(ctx, "openrouter", 0, false)
	if err != nil || key != "sample" {
		t.Fatal("missing account", err)
	}
}

func TestDeviceFlow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/device_authorization" {
			_, _ = io.WriteString(
				w,
				`{"verification_uri_complete":"https://example.invalid/confirm","device_code":"test","user_code":"ABC","interval":1,"expires_in":10}`,
			)
			return
		}
		if r.FormValue("device_code") != "test" {
			t.Error("wrong device code")
		}
		_, _ = io.WriteString(w, `{"access_token":"sample","refresh_token":"refresh","expires_in":3600}`)
	}))
	defer server.Close()
	store := Store{Dir: t.TempDir(), client: &client{http: server.Client(), kimi: server.URL}}
	var out strings.Builder
	if err := store.Login(t.Context(), "kimi-coding", &out); err != nil || !strings.Contains(out.String(), "ABC") {
		t.Fatal(err)
	}
}
