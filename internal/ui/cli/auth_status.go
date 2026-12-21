package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/bedrock"
	"github.com/gonnafaraway/pi-go/internal/integration/external/oauth"
)

type AuthStatusError struct{ Code int }

func (s *AuthStatusError) Error() string { return "provider authentication not ready" }

type authStatus struct {
	Status      string `json:"status"`
	Provider    string `json:"provider"`
	Reason      string `json:"reason,omitempty"`
	AuthType    string `json:"authType,omitempty"`
	Credentials string `json:"credentials,omitempty"`
}

func (o authOptions) report(out io.Writer, status, reason, kind, secret string) error {
	result := authStatus{Status: status, Provider: o.provider, Reason: reason, AuthType: kind}
	if result.Provider == "" {
		result.Provider = o.model
	}
	if o.credentials && status == "ready" {
		if secret == "" {
			return o.report(out, "not_ready", "credential_not_available", "", "")
		}
		result.Credentials = secret
	}
	var err error
	if o.structured {
		err = json.NewEncoder(out).Encode(result)
	} else {
		text := status
		if result.Credentials != "" {
			text = result.Credentials
		}
		_, err = fmt.Fprintln(out, text)
	}
	if err != nil {
		return err
	}
	switch status {
	case "ready":
		return nil
	case "not_ready":
		return &AuthStatusError{1}
	default:
		return &AuthStatusError{2}
	}
}

func (o authOptions) check(ctx context.Context, reg config.Registry, store oauth.Store, out io.Writer) error {
	missing := func() error { return o.report(out, "not_ready", "credentials_not_configured", "", "") }
	invalid := func() error { return o.report(out, "invalid", "invalid_state", "", "") }
	e, err := reg.Resolve(o.provider, o.model, "")
	if err != nil {
		if errors.Is(err, config.ErrMissingVariable) || !reg.Authenticated(o.provider) {
			return missing()
		}
		return invalid()
	}
	// Cloud SDK profiles authorize requests without exporting a portable key.
	if e.Bedrock.UseCredentialChain {
		if !bedrock.Available(e.Bedrock.Profile) {
			return missing()
		}
		return o.report(out, "ready", "", "api_key", "")
	}
	if e.Token != nil && o.provider == "google-vertex" {
		return o.report(out, "ready", "", "api_key", "")
	}
	if e.Token == nil {
		key := apiCredential(e)
		if key == "" {
			return missing()
		}
		return o.report(out, "ready", "", "api_key", key)
	}
	var token string
	if o.noRefresh {
		c, err := store.Get(o.provider)
		if err != nil {
			return invalid()
		}
		token = c.Access
	} else {
		token, err = store.Token(ctx, o.provider, 0, true)
		if err != nil {
			return invalid()
		}
	}
	if token == "" {
		return missing()
	}
	return o.report(out, "ready", "", "oauth", token)
}

func apiCredential(e config.Endpoint) string {
	if e.Key != "" {
		return e.Key
	}
	for k, v := range e.Headers {
		if strings.EqualFold(k, "authorization") {
			scheme, value, ok := strings.Cut(v, " ")
			if ok && strings.EqualFold(scheme, "bearer") {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func (o authOptions) printCredential(ctx context.Context, reg config.Registry, store oauth.Store, out io.Writer) error {
	e, err := reg.Resolve(o.provider, o.model, "")
	if err != nil {
		return err
	}
	var value string
	if o.action == "print-bearer-token" && e.Token != nil && o.provider != "google-vertex" {
		value, err = store.Token(ctx, o.provider, o.expiry, true)
		if err != nil {
			return err
		}
	}
	if o.action == "print-api-key" && e.Token == nil {
		value = apiCredential(e)
	}
	if value == "" {
		return errors.New("requested credential type unavailable")
	}
	_, err = fmt.Fprintln(out, value)
	return err
}
