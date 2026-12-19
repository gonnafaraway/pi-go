package oauth

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCodexDeviceFlowAndRefresh(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/accounts/deviceauth/usercode":
			_, _ = io.WriteString(w, `{"device_auth_id":"device","user_code":"AB-CD","interval":"0"}`)
		case "/api/accounts/deviceauth/token":
			_, _ = io.WriteString(w, `{"authorization_code":"code","code_verifier":"verifier"}`)
		case "/oauth/token":
			if r.FormValue("client_id") != codexClientID {
				t.Error("wrong client")
			}
			switch r.FormValue("grant_type") {
			case "authorization_code":
				if r.FormValue("code") != "code" || r.FormValue("code_verifier") != "verifier" {
					t.Error("wrong grant")
				}
				_, _ = fmt.Fprint(w, `{"access_token":"initial","refresh_token":"refresh","expires_in":2}`)
			case "refresh_token":
				if r.FormValue("refresh_token") != "refresh" {
					t.Error("wrong refresh")
				}
				_, _ = fmt.Fprint(w, `{"access_token":"fresh","refresh_token":"rotated","expires_in":3600}`)
			default:
				t.Error("wrong exchange")
			}
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	store := Store{Dir: t.TempDir(), client: &client{codex: server.URL, http: server.Client()}}
	var out strings.Builder
	if err := store.Login(t.Context(), "openai-codex", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "AB-CD") || !strings.Contains(out.String(), codexVerificationURL) ||
		strings.Contains(out.String(), "initial") {
		t.Fatal("incorrect sign-in instructions")
	}
	if got, err := store.Token(t.Context(), "openai-codex", time.Minute, true); err != nil || got != "fresh" {
		t.Fatal(err)
	}
	if cred, err := store.Get("openai-codex"); err != nil || cred.Refresh != "rotated" {
		t.Fatal(err)
	}
}
