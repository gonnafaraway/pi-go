package oauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

const (
	xaiClientID  = "b1a00492-073a-47ea-816f-4c329264a828"
	xaiTokenURL  = "https://auth.x.ai/oauth2/token"
	metaClientID = "1031625952748946"
	metaTokenURL = "https://auth.meta.com/oidc/device/token/"
	deviceGrant  = "urn:ietf:params:oauth:grant-type:device_code"
	deviceForm   = "application/x-www-form-urlencoded"
)

type deviceCode struct {
	Code         string `json:"device_code"`
	User         string `json:"user_code"`
	Verification string `json:"verification_uri"`
	Complete     string `json:"verification_uri_complete"`
	Expires      int    `json:"expires_in"`
	Interval     int    `json:"interval"`
}

func (d deviceCode) link(provider string) (string, error) {
	if d.Code == "" || d.User == "" {
		return "", errors.New("missing device or user code")
	}
	want := "auth.meta.com"
	if provider == "xai" {
		want = "accounts.x.ai"
		if d.Expires <= 0 || d.Verification == "" {
			return "", errors.New("invalid device authorization from xAI")
		}
	}
	check := func(link string) bool {
		u, err := url.Parse(link)
		return err == nil && strings.EqualFold(u.Host, want) && trustedLogin(link)
	}
	if d.Complete != "" {
		if check(d.Complete) && (provider != "xai" || check(d.Verification)) {
			return d.Complete, nil
		}
		if provider == "xai" {
			return "", errors.New("invalid device verification link from xAI")
		}
	}
	if check(d.Verification) {
		return d.Verification, nil
	}
	return "", errors.New("invalid device verification link")
}

func (c *client) deviceLogin(ctx context.Context, provider string, out io.Writer) (Credential, error) {
	start, endpoint, id := "https://auth.meta.com/oidc/device/authorization/", metaTokenURL, metaClientID
	form := url.Values{}
	if provider == "xai" {
		start, endpoint, id = "https://auth.x.ai/oauth2/device/code", xaiTokenURL, xaiClientID
		form.Set("scope", "openid profile email offline_access grok-cli:access api:access")
		form.Set("referrer", "pi")
	}
	form.Set("client_id", id)
	var device deviceCode
	status, err := c.post(ctx, start, deviceForm, form.Encode(), &device)
	if err != nil {
		return Credential{}, err
	}
	if status < 200 || status >= 300 {
		return Credential{}, fmt.Errorf("%s device authorization failed (HTTP %d)", provider, status)
	}
	link, err := device.link(provider)
	if err != nil {
		return Credential{}, err
	}
	if err := c.showLogin(out, link, device.User); err != nil {
		return Credential{}, err
	}
	t, err := c.pollDevice(ctx, device, id, endpoint)
	if err != nil {
		return Credential{}, err
	}
	if provider == "xai" {
		return xaiCredential(t, "")
	}
	return c.metaKey(ctx, t.Access)
}

// pollDevice observes the provider-specific initial delay and slow-down
// responses without running past either the code lifetime or caller deadline.
func (c *client) pollDevice(ctx context.Context, d deviceCode, id, endpoint string) (token, error) {
	if d.Expires <= 0 {
		d.Expires = 900
	}
	if d.Interval <= 0 {
		d.Interval = 5
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(d.Expires, 3600))*time.Second)
	defer cancel()
	form := url.Values{"grant_type": {deviceGrant}, "device_code": {d.Code}, "client_id": {id}}.Encode()
	for first := true; ; first = false {
		if !first || id != radiusClient {
			select {
			case <-ctx.Done():
				return token{}, ctx.Err()
			case <-time.After(time.Duration(min(d.Interval, 3600)) * time.Second):
			}
		}
		var t token
		if endpoint == xaiTokenURL {
			t.Expires = 3600
		}
		status, err := c.post(ctx, endpoint, deviceForm, form, &t)
		if err != nil {
			return token{}, err
		}
		if status >= 200 && status < 300 && t.Access != "" && t.Error == "" {
			return t, nil
		}
		switch t.Error {
		case "authorization_pending":
		case "slow_down":
			if t.Interval > 0 {
				d.Interval = t.Interval
			} else {
				d.Interval = min(d.Interval, 3600) + 5
			}
		case "authorization_denied", "access_denied", "expired_token":
			return token{}, errors.New("device login expired or denied")
		default:
			return token{}, fmt.Errorf("device token exchange failed (HTTP %d)", status)
		}
	}
}
