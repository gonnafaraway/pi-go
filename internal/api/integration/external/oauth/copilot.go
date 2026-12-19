package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func (c *client) copilot(parent context.Context, out io.Writer) (Credential, error) {
	id := strings.TrimSpace(os.Getenv("PI_GITHUB_CLIENT_ID"))
	if id == "" {
		return Credential{}, errors.New("set PI_GITHUB_CLIENT_ID to a GitHub OAuth app with device flow enabled")
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	var device struct {
		Code         string `json:"device_code"`
		User         string `json:"user_code"`
		Verification string `json:"verification_uri"`
		Expires      int    `json:"expires_in"`
		Interval     int    `json:"interval"`
	}
	const form = "application/x-www-form-urlencoded"
	status, err := c.post(
		ctx,
		"https://github.com/login/device/code",
		form,
		url.Values{"client_id": {id}, "scope": {"read:user"}}.Encode(),
		&device,
	)
	if err != nil {
		return Credential{}, err
	}
	if status != http.StatusOK || device.Verification != "https://github.com/login/device" || device.Code == "" ||
		device.User == "" ||
		device.Expires < 1 {
		return Credential{}, errors.New("invalid GitHub device authorization")
	}
	if err = c.showLogin(out, device.Verification, device.User); err != nil {
		return Credential{}, err
	}
	if device.Interval <= 0 {
		device.Interval = 5
	}
	wait, stop := context.WithTimeout(ctx, time.Duration(min(device.Expires, 900))*time.Second)
	defer stop()
	body := url.Values{
		"client_id":   {id},
		"device_code": {device.Code},
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
	}.Encode()
	for {
		select {
		case <-wait.Done():
			return Credential{}, wait.Err()
		case <-time.After(time.Duration(min(device.Interval, 900)) * time.Second):
		}
		var t token
		status, err = c.post(wait, "https://github.com/login/oauth/access_token", form, body, &t)
		if err != nil {
			return Credential{}, err
		}
		if status == 200 && t.Access != "" && t.Error == "" {
			return c.copilotToken(wait, t.Access)
		}
		switch t.Error {
		case "authorization_pending":
		case "slow_down":
			device.Interval = max(device.Interval+5, t.Interval)
		case "access_denied", "expired_token":
			return Credential{}, errors.New("GitHub device login expired or denied")
		default:
			return Credential{}, fmt.Errorf("GitHub device exchange failed (HTTP %d)", status)
		}
	}
}

func (c *client) copilotToken(ctx context.Context, refresh string) (Credential, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/copilot_internal/v2/token", nil)
	if err != nil {
		return Credential{}, err
	}
	req.Header.Set("Authorization", "Bearer "+refresh)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "pi-go")
	res, err := c.http.Do(req)
	if err != nil {
		return Credential{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var reply struct {
		Token   string
		Expires int64 `json:"expires_at"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply) != nil ||
		reply.Token == "" ||
		reply.Expires <= time.Now().Unix()+300 ||
		reply.Expires > 253402300799 {
		return Credential{}, fmt.Errorf("invalid Copilot token response (HTTP %d)", res.StatusCode)
	}
	return Credential{Type: "oauth", Refresh: refresh, Access: reply.Token, Expires: (reply.Expires - 300) * 1000}, nil
}
