package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

type discoveryState struct {
	Issuer      string             `json:"authorizationServerUrl"`
	Server      authServer         `json:"authorizationServerMetadata"`
	Resource    *protectedResource `json:"resourceMetadata,omitempty"`
	MetadataURL string             `json:"resourceMetadataUrl,omitempty"`
}

type protectedResource struct {
	Resource string   `json:"resource"`
	Issuers  []string `json:"authorization_servers,omitempty"`
	Scopes   []string `json:"scopes_supported,omitempty"`
}

type authServer struct {
	Issuer        string   `json:"issuer"`
	Authorization string   `json:"authorization_endpoint"`
	Token         string   `json:"token_endpoint"`
	Registration  string   `json:"registration_endpoint,omitempty"`
	ResponseTypes []string `json:"response_types_supported"`
	PKCE          []string `json:"code_challenge_methods_supported,omitempty"`
	Methods       []string `json:"token_endpoint_auth_methods_supported,omitempty"`
	RequireIssuer bool     `json:"authorization_response_iss_parameter_supported,omitempty"`
	Documents     bool     `json:"client_id_metadata_document_supported,omitempty"`
}

var challengeParam = regexp.MustCompile(`(?i)(?:^|[,\s])(scope|resource_metadata)\s*=\s*(?:"([^"]*)"|([^\s,]+))`)

func parseChallenge(headers []string) (metadata, scope string) {
	for _, header := range headers {
		fields := strings.Fields(header)
		if len(fields) == 0 || !strings.EqualFold(fields[0], "Bearer") && !strings.EqualFold(fields[0], "DPoP") {
			continue
		}
		for _, p := range challengeParam.FindAllStringSubmatch(header, -1) {
			value := p[2] + p[3]
			if strings.EqualFold(p[1], "scope") {
				scope = value
			} else {
				metadata = value
			}
		}
	}
	return metadata, scope
}

func loopback(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func oauthURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		(u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname()))) {
		return nil, errors.New("OAuth requires HTTPS or a loopback HTTP address")
	}
	return u, nil
}

// Metadata and token requests never inherit MCP headers or follow redirects.
func oauthRequest(ctx context.Context, req *http.Request, result any) (int, error) {
	client := http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req.WithContext(ctx))
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("OAuth request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return 0, errors.New("invalid OAuth response size")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var rejection struct{ Error string }
		if json.Unmarshal(data, &rejection) == nil &&
			(rejection.Error == "invalid_grant" || rejection.Error == "invalid_client") {
			return resp.StatusCode, errGrantRejected
		}
		return resp.StatusCode, fmt.Errorf("OAuth endpoint returned HTTP %d", resp.StatusCode)
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) || json.Unmarshal(data, result) != nil {
		return 0, errors.New("invalid OAuth response")
	}
	return resp.StatusCode, nil
}

func readMetadata(ctx context.Context, addresses []string, result any) (bool, error) {
	for _, address := range addresses {
		if _, err := oauthURL(address); err != nil {
			return false, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return false, err
		}
		req.Header.Set("MCP-Protocol-Version", statelessVersion)
		status, err := oauthRequest(ctx, req, result)
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
			continue
		}
		return err == nil, err
	}
	return false, nil
}

func (a account) discover(ctx context.Context, metadata string) (discoveryState, error) {
	var state discoveryState
	server, err := oauthURL(a.server)
	if err != nil {
		return state, err
	}
	origin := server.Scheme + "://" + server.Host
	resourceURLs := []string{metadata}
	if metadata == "" {
		base := origin + "/.well-known/oauth-protected-resource"
		resourceURLs = slices.Compact([]string{base + strings.TrimSuffix(server.EscapedPath(), "/"), base})
	}
	var resource protectedResource
	found, err := readMetadata(ctx, resourceURLs, &resource)
	if err != nil {
		return state, err
	}
	issuer := origin + "/"
	if found {
		resourceURL, err := oauthURL(resource.Resource)
		if err != nil || resourceURL.Scheme != server.Scheme || !strings.EqualFold(resourceURL.Host, server.Host) ||
			!strings.HasPrefix(
				strings.TrimSuffix(server.EscapedPath(), "/")+"/",
				strings.TrimSuffix(resourceURL.EscapedPath(), "/")+"/",
			) {
			return state, errors.New("OAuth resource does not match the MCP server")
		}
		state.Resource = &resource
		state.MetadataURL = metadata
		if len(resource.Issuers) > 0 {
			issuer = resource.Issuers[0]
		}
	}
	custom := a.settings.AuthServerMetadataURL
	addresses := []string{custom}
	if custom == "" {
		base, err := oauthURL(issuer)
		if err != nil || base.RawQuery != "" {
			return state, errors.New("invalid OAuth issuer")
		}
		root := base.Scheme + "://" + base.Host
		path := strings.TrimSuffix(base.EscapedPath(), "/")
		addresses = []string{
			root + "/.well-known/oauth-authorization-server" + path,
			root + "/.well-known/openid-configuration" + path,
		}
		if path != "" {
			addresses = append(addresses, root+path+"/.well-known/openid-configuration")
		}
	}
	found, err = readMetadata(ctx, addresses, &state.Server)
	if err != nil {
		return state, err
	}
	if !found {
		if custom != "" {
			return state, errors.New("missing OAuth server metadata")
		}
		u, _ := url.Parse(issuer)
		root := u.Scheme + "://" + u.Host
		state.Server = authServer{
			Issuer:        issuer,
			Authorization: root + "/authorize",
			Token:         root + "/token",
			Registration:  root + "/register",
			ResponseTypes: []string{"code"},
		}
	}
	s := state.Server
	if custom == "" && strings.TrimSuffix(issuer, "/") != strings.TrimSuffix(s.Issuer, "/") {
		return state, errors.New("OAuth issuer mismatch")
	}
	for _, address := range []string{s.Issuer, s.Authorization, s.Token} {
		if _, err := oauthURL(address); err != nil {
			return state, err
		}
	}
	if !slices.Contains(s.ResponseTypes, "code") || s.PKCE != nil && !slices.Contains(s.PKCE, "S256") {
		return state, errors.New("MCP sign-in requires OAuth authorization codes with S256 PKCE")
	}
	state.Issuer = s.Issuer
	return state, nil
}
