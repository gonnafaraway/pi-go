package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Public OAuth client identifier and verification page used by Pi's Codex adapter.
const (
	codexClientID        = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexVerificationURL = "https://auth.openai.com/codex/device"
)

func (c *client) codexDevice(parent context.Context, out io.Writer) (Credential, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	var d struct {
		ID       string          `json:"device_auth_id"`
		Code     string          `json:"user_code"`
		Interval json.RawMessage `json:"interval"`
	}
	input, _ := json.Marshal(map[string]string{"client_id": codexClientID})
	status, err := c.post(ctx, c.codex+"/api/accounts/deviceauth/usercode", "application/json", string(input), &d)
	if err != nil {
		return Credential{}, err
	}
	seconds, err := strconv.Atoi(strings.Trim(string(d.Interval), "\""))
	if status != 200 || err != nil || seconds < 0 || seconds > 900 || d.ID == "" || d.Code == "" ||
		strings.ContainsAny(d.Code, "\r\n\x1b") {
		return Credential{}, errors.New("invalid Codex device authorization")
	}
	if err := c.showLogin(out, codexVerificationURL, d.Code); err != nil {
		return Credential{}, err
	}
	poll, _ := json.Marshal(map[string]string{"device_auth_id": d.ID, "user_code": d.Code})
	for {
		select {
		case <-ctx.Done():
			return Credential{}, ctx.Err()
		case <-time.After(time.Duration(seconds) * time.Second):
		}
		var grant struct {
			Code     string `json:"authorization_code"`
			Verifier string `json:"code_verifier"`
		}
		status, err = c.post(ctx, c.codex+"/api/accounts/deviceauth/token", "application/json", string(poll), &grant)
		if status == 403 || status == 404 {
			seconds = max(1, seconds)
			continue
		}
		if err != nil {
			return Credential{}, err
		}
		if status != 200 || grant.Code == "" || grant.Verifier == "" {
			return Credential{}, fmt.Errorf("failed Codex authorization (HTTP %d)", status)
		}
		return c.codexToken(ctx, url.Values{
			"grant_type": {"authorization_code"}, "code": {grant.Code}, "code_verifier": {grant.Verifier},
			"redirect_uri": {c.codex + "/deviceauth/callback"},
		})
	}
}

func (c *client) codexToken(ctx context.Context, form url.Values) (Credential, error) {
	form.Set("client_id", codexClientID)
	cred, _, err := c.exchangeAt(ctx, c.codex+"/oauth/token", form)
	return cred, err
}
