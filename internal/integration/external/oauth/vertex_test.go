package oauth

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

type vertexTransport func(*http.Request) (*http.Response, error)

func (f vertexTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleUserRefresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adc.json")
	raw := `{"type":"authorized_user","client_id":"test","client_secret":"demo","refresh_token":"refresh"}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	hits := 0
	client := http.Client{Transport: vertexTransport(func(r *http.Request) (*http.Response, error) {
		hits++
		if r.URL.String() != googleTokenURL || r.FormValue("refresh_token") != "refresh" ||
			r.FormValue("client_id") != "test" {
			t.Error("wrong refresh request")
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(
				strings.NewReader(`{"access_token":"token","expires_in":3600,"token_type":"Bearer"}`),
			),
		}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &client)
	fetch := VertexToken(path)
	for range 2 {
		if token, err := fetch(ctx); err != nil || token != "token" {
			t.Fatal(err)
		}
	}
	if hits != 1 {
		t.Fatal("cache miss", hits)
	}
	for _, bad := range []string{`{"type":"authorized_user","token_uri":"https://other.invalid"}`, `{"type":"external_account"}`, `{"type":"service_account"}`, `{"type":"authorized_user"}`} {
		if _, err := exchangeGoogle(ctx, []byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if hits != 1 {
		t.Fatal("unexpected exchange")
	}
}
