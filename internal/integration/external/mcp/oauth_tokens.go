package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

var errGrantRejected = errors.New("OAuth credentials were rejected")

func (a account) register(
	ctx context.Context,
	d discoveryState,
	callback *url.URL,
	scope string,
) (*oauthClient, error) {
	settings := a.settings
	if settings.ClientID != "" {
		if settings.ClientRegistration == "cimd" {
			return nil, errors.New("CIMD cannot use a configured client ID")
		}
		return nil, nil
	}
	server := d.Server
	if settings.ClientRegistration == "cimd" {
		if !server.Documents || !slices.Contains(server.Methods, "none") || callback.Path != "/callback" ||
			callback.Hostname() == "::1" {
			return nil, errors.New("server or callback does not support Pi client metadata documents")
		}
		base := "https://pi.dev/oauth"
		if !server.RequireIssuer {
			hash := sha256.Sum256([]byte(a.server))
			suffix := "/" + base64.RawURLEncoding.EncodeToString(hash[:9])
			callback.Path += suffix
			base += suffix
		}
		return &oauthClient{ID: base + "/client.json", Redirects: []string{callback.String()}, Method: "none"}, nil
	}
	if server.Registration == "" {
		return nil, errors.New("configure an OAuth client ID for this server")
	}
	if _, err := oauthURL(server.Registration); err != nil {
		return nil, err
	}
	name := settings.ClientName
	if name == "" {
		name = "pi-go"
	}
	body := object{
		"client_name": name, "redirect_uris": []string{callback.String()},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"application_type": "native", "token_endpoint_auth_method": "none",
	}
	if scope != "" {
		body["scope"] = scope
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.Registration, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var client oauthClient
	if _, err := oauthRequest(ctx, req, &client); err != nil {
		return nil, err
	}
	if client.ID == "" {
		return nil, errors.New("missing OAuth client ID")
	}
	if client.Redirects == nil {
		client.Redirects = []string{callback.String()}
	}
	return &client, nil
}

func (a account) client(state *oauthState) (oauthClient, error) {
	if a.settings.ClientID != "" {
		return oauthClient{ID: a.settings.ClientID, Secret: os.ExpandEnv(a.settings.ClientSecret)}, nil
	}
	if state.Client == nil || state.Client.ID == "" {
		return oauthClient{}, errGrantRejected
	}
	return *state.Client, nil
}

func (a account) exchange(ctx context.Context, state *oauthState, form url.Values) error {
	client, err := a.client(state)
	if err != nil {
		return err
	}
	server := state.Discovery.Server
	if _, err := oauthURL(server.Token); err != nil {
		return errGrantRejected
	}
	if resource := state.Discovery.Resource; resource != nil {
		form.Set("resource", resource.Resource)
	}
	method := client.Method
	if method == "" {
		switch {
		case client.Secret == "":
			method = "none"
		case len(server.Methods) == 0 || slices.Contains(server.Methods, "client_secret_basic"):
			method = "client_secret_basic"
		default:
			method = "client_secret_post"
		}
	}
	switch method {
	case "none":
		form.Set("client_id", client.ID)
	case "client_secret_post", "client_secret_basic":
		if client.Secret == "" {
			return errGrantRejected
		}
		if method == "client_secret_post" {
			form.Set("client_id", client.ID)
			form.Set("client_secret", client.Secret)
		}
	default:
		return errors.New("unsupported OAuth client authentication method")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if method == "client_secret_basic" {
		req.SetBasicAuth(client.ID, client.Secret)
	}
	var next oauthTokens
	if _, err := oauthRequest(ctx, req, &next); err != nil {
		return err
	}
	if next.Access == "" || strings.ContainsAny(next.Access, " \t\r\n") || !strings.EqualFold(next.Type, "Bearer") {
		return errors.New("invalid OAuth bearer token response")
	}
	if next.Refresh == "" {
		next.Refresh = state.Tokens.Refresh
	}
	if next.Scope == "" {
		next.Scope = state.Tokens.Scope
	}
	state.Tokens = next
	state.Expires = 0
	if next.Lifetime != nil {
		if *next.Lifetime < 0 || *next.Lifetime > 1<<52 {
			return errors.New("invalid OAuth token lifetime")
		}
		state.Expires = time.Now().UnixMilli() + *next.Lifetime*1000
	}
	return nil
}
