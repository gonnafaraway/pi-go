package oauth

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type mockCopilot func(*http.Request) (*http.Response, error)

func (m mockCopilot) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestCopilotDeviceExchange(t *testing.T) {
	t.Setenv("PI_GITHUB_CLIENT_ID", "fixture-client")
	calls := 0
	mock := mockCopilot(func(r *http.Request) (*http.Response, error) {
		calls++
		var data string
		switch r.URL.String() {
		case "https://github.com/login/device/code":
			if r.FormValue("client_id") != "fixture-client" || r.FormValue("scope") != "read:user" {
				t.Fatal("invalid device request")
			}
			data = `{"device_code":"test-device","user_code":"ABC","verification_uri":"https://github.com/login/device","expires_in":900,"interval":1}`
		case "https://github.com/login/oauth/access_token":
			if r.FormValue("device_code") != "test-device" {
				t.Fatal("missing device code")
			}
			data = `{"access_token":"test-refresh"}`
		case "https://api.github.com/copilot_internal/v2/token":
			if r.Header.Get("Authorization") != "Bearer test-refresh" {
				t.Fatal("bad token request")
			}
			data = fmt.Sprintf(`{"token":"test-access-%d","expires_at":%d}`, calls, time.Now().Unix()+3600)
		default:
			t.Fatal("unexpected URL")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	s := Store{Dir: t.TempDir(), client: &client{http: &http.Client{Transport: mock}}}
	var out bytes.Buffer
	const provider = "github-copilot"
	if err := s.Login(t.Context(), provider, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "test-") || !strings.Contains(out.String(), "ABC") {
		t.Fatal("invalid login output")
	}
	cred, err := s.Get(provider)
	if err != nil || cred.Access != "test-access-3" || cred.Refresh != "test-refresh" {
		t.Fatal(err)
	}
	cred.Expires = 1
	if err = s.Save(t.Context(), provider, cred); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Token(t.Context(), provider, time.Minute, true); err != nil || v != "test-access-4" {
		t.Fatal("refresh failed", err)
	}
}
