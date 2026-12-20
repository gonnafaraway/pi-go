package oauth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func deviceReply(status int, body string) (*http.Response, error) {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestSubscriptionDeviceLogin(t *testing.T) {
	for _, provider := range []string{"xai", "meta"} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				start, endpoint, id, link := "https://auth.x.ai/oauth2/device/code", xaiTokenURL, xaiClientID, "https://accounts.x.ai/oauth2/device"
				if provider == "meta" {
					start, endpoint, id, link = "https://auth.meta.com/oidc/device/authorization/", metaTokenURL, metaClientID, "https://auth.meta.com/oauth/device/"
				}
				polls, mints := 0, 0
				begin := time.Now()
				transport := vertexTransport(func(r *http.Request) (*http.Response, error) {
					if r.Method != "POST" {
						t.Fatal("expected POST")
					}
					if r.URL.String() == "https://api.meta.ai/muse-code/key" {
						if provider != "meta" || r.Header.Get("Authorization") != "Bearer identity" ||
							r.Header.Get("X-Api-Version") != "1.0.0" {
							t.Fatal("invalid identity exchange")
						}
						mints++
						return deviceReply(200, fmt.Sprintf(`{"api_key":"inference-%d"}`, mints))
					}
					if r.FormValue("client_id") != id || r.Header.Get("Authorization") != "" {
						t.Fatal("incorrect client or leaked token")
					}
					if r.URL.String() == start {
						if provider == "xai" &&
							(r.FormValue("referrer") != "pi" || !strings.Contains(r.FormValue("scope"), "api:access")) {
							t.Fatal("missing xAI scope")
						}
						return deviceReply(
							200,
							fmt.Sprintf(
								`{"verification_uri":%q,"verification_uri_complete":%q,"user_code":"ABCD","device_code":"private-code","expires_in":120}`,
								link,
								link+"?code=ABCD",
							),
						)
					}
					if r.URL.String() != endpoint {
						t.Fatal(r.URL)
					}
					if r.FormValue("grant_type") == "refresh_token" {
						if provider != "xai" || r.FormValue("refresh_token") != "refresh" {
							t.Fatal("invalid refresh")
						}
						return deviceReply(200, `{"access_token":"inference-2","expires_in":7200}`)
					}
					if r.FormValue("device_code") != "private-code" || r.FormValue("grant_type") != deviceGrant {
						t.Fatal("missing device code")
					}
					polls++
					switch polls {
					case 1:
						return deviceReply(400, `{"error":"authorization_pending"}`)
					case 2:
						return deviceReply(400, `{"error":"slow_down","interval":7}`)
					case 3:
						return deviceReply(400, `{"error":"slow_down"}`)
					}
					if provider == "meta" {
						return deviceReply(200, `{"access_token":"identity"}`)
					}
					return deviceReply(200, `{"access_token":"inference-1","refresh_token":"refresh"}`)
				})
				store := Store{Dir: dir, client: &client{http: &http.Client{Transport: transport}}}
				var out bytes.Buffer
				if err := store.Login(t.Context(), provider, &out); err != nil {
					t.Fatal(err)
				}
				if elapsed := time.Since(begin); elapsed != 29*time.Second || polls != 4 {
					t.Fatal(elapsed, polls)
				}
				if strings.Contains(out.String(), "private-code") ||
					!strings.Contains(out.String(), link+"?code=ABCD") {
					t.Fatal("wrong sign-in output")
				}
				saved, err := store.Get(provider)
				if err != nil || saved.Access != "inference-1" {
					t.Fatal("wrong access", err)
				}
				lifetime := 55 * time.Minute
				if provider == "meta" {
					lifetime = 24 * time.Hour
				}
				if saved.Expires != time.Now().Add(lifetime).UnixMilli() {
					t.Fatal("wrong expiry")
				}
				time.Sleep(lifetime + time.Minute)
				value, err := store.Token(t.Context(), provider, 0, true)
				if err != nil || value != "inference-2" {
					t.Fatal("renewal failed", err)
				}
				updated, err := store.Get(provider)
				if err != nil || updated.Refresh != saved.Refresh {
					t.Fatal("lost refresh credential")
				}
			})
		})
	}
}

func TestDeviceGrantExpiryAndLinks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := client{http: &http.Client{Transport: vertexTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("polled after expiry")
			return nil, nil
		})}}
		if _, err := c.pollDevice(
			t.Context(),
			deviceCode{Expires: 1, Interval: 5},
			"id",
			xaiTokenURL,
		); !errors.Is(
			err,
			context.DeadlineExceeded,
		) {
			t.Fatal(err)
		}
	})
	d := deviceCode{Code: "code", User: "user", Verification: "https://accounts.x.ai/oauth2/device", Expires: 60}
	for _, bad := range []string{
		"http://accounts.x.ai/oauth2/device", "https://accounts.x.ai.other.invalid/oauth2/device",
		"https://accounts.x.ai@other.invalid/oauth2/device", "https://auth.meta.com/oauth/device/",
	} {
		d.Complete = bad
		if _, err := d.link("xai"); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}
