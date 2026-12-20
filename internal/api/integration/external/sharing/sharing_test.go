package sharing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRadius(t *testing.T) {
	if _, err := New("radius", RadiusAccess{}); err == nil {
		t.Fatal("missing account accepted")
	}
	file := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest, err := New("auto", RadiusAccess{BaseURL: "https://radius.pi.dev/v1", Key: "fixture"})
	if err != nil || !dest.Radius() {
		t.Fatal("missing radius route")
	}
	for _, code := range []int{200, 307, 401} {
		hits := 0
		dest.transport = roundTrip(func(req *http.Request) (*http.Response, error) {
			hits++
			data, err := io.ReadAll(req.Body)
			if err != nil || string(data) != "{}\n" || req.Header.Get("Authorization") != "Bearer fixture" ||
				req.URL.Host != "radius.pi.dev" ||
				req.URL.Query().Get("visibility") != "organization" ||
				req.ContentLength != 3 {
				t.Fatal("bad upload")
			}
			return &http.Response{
				StatusCode: code,
				Header:     http.Header{"Location": {"https://elsewhere.invalid"}},
				Body: io.NopCloser(
					strings.NewReader(`{"artifact":{"canonical_url":"https://example.invalid/view"}}`),
				),
			}, nil
		})
		link, err := dest.Upload(t.Context(), file)
		if hits != 1 || (err == nil) != (code == 200) || code == 200 && link != "https://example.invalid/view" {
			t.Fatal("unexpected response", code, link, err)
		}
	}
}

func TestRadiusShareUsesConfirmedGateway(t *testing.T) {
	file := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	endpoint := RadiusAccess{
		BaseURL: "https://team.example.invalid/v1",
		Token: func(context.Context) (string, error) {
			calls++
			if calls == 1 {
				return "", errors.New("login expired")
			}
			return "fresh", nil
		},
	}
	dest, err := New("auto", endpoint)
	if err != nil || !dest.Radius() || dest.Origin() != "https://team.example.invalid" || calls != 0 {
		t.Fatal("missing confirmation target", err)
	}
	t.Setenv("PI_RADIUS_GATEWAY", "https://elsewhere.invalid")
	hits := 0
	dest.transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		hits++
		if req.URL.Host != "team.example.invalid" || req.URL.Path != "/v1/artifacts" ||
			req.Header.Get("Authorization") != "Bearer fresh" {
			t.Fatal("wrong Radius upload target")
		}
		return &http.Response{
			StatusCode: 200,
			Body: io.NopCloser(
				strings.NewReader(`{"artifact":{"canonical_url":"https://team.example.invalid/session"}}`),
			),
		}, nil
	})
	dest.gist = func(context.Context, string) ([]byte, error) { t.Fatal("unexpected fallback"); return nil, nil }
	if _, err := dest.Upload(t.Context(), file); err == nil || hits != 0 || calls != 1 {
		t.Fatal("sent export after failed refresh")
	}
	if _, err := dest.Upload(t.Context(), file); err != nil || hits != 1 || calls != 2 {
		t.Fatal("upload failed", err)
	}
	for _, bad := range []string{"http://attacker.invalid/v1", "https://user@other.invalid/v1", "https://pi.dev/v1?redirect=foo", ""} {
		endpoint.BaseURL = bad
		if _, err := New("radius", endpoint); err == nil {
			t.Fatal("invalid origin", bad)
		}
	}
}

func TestGist(t *testing.T) {
	t.Setenv("PI_SHARE_VIEWER_URL", "")
	dest, err := New("gist", RadiusAccess{Key: "ignored-fixture"})
	if err != nil || dest.Radius() {
		t.Fatal("wrong destination")
	}
	dest.gist = func(_ context.Context, path string) ([]byte, error) {
		if path != "session.html" {
			t.Fatal(path)
		}
		return []byte("https://gist.github.com/user/ab1234\n"), nil
	}
	links, err := dest.Upload(t.Context(), "session.html")
	if err != nil || !strings.HasPrefix(links, "https://pi.dev/session/#ab1234\n") {
		t.Fatal(links, err)
	}
	if _, err = gistLinks("https://gist.github.com@elsewhere.invalid/ab1234"); err == nil {
		t.Fatal("unexpected host")
	}
}
