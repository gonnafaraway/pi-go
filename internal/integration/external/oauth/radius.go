package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

const (
	radiusDefault = "https://radius.pi.dev"
	radiusClient  = "pi-gateway"
	radiusScope   = "gateway offline_access"
)

// RadiusOrigin resolves the configured issuer before the browser opens or
// a token is read. An HTTP endpoint is only valid on the local loopback.
func RadiusOrigin() (string, error) {
	value := strings.TrimSpace(os.Getenv("PI_RADIUS_GATEWAY"))
	if value == "" {
		return radiusDefault, nil
	}
	return ParseRadiusOrigin(value)
}

// ParseRadiusOrigin canonicalizes the issuer for credential binding.
func ParseRadiusOrigin(value string) (string, error) {
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	u, err := url.Parse(strings.TrimRight(value, "/"))
	if err != nil || !validRadiusURL(u) || u.Path != "" || u.RawQuery != "" || u.ForceQuery {
		return "", errors.New("PI_RADIUS_GATEWAY must be an HTTPS origin or a loopback HTTP origin")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

func validRadiusURL(u *url.URL) bool {
	if u == nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Host, "\\") {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	loopback := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	return u.Scheme == "http" && loopback
}

// CheckRadiusOrigin also protects already valid access tokens. Older
// credentials without an issuer are accepted only on the built-in gateway.
func (v Credential) CheckRadiusOrigin(origin string) error {
	issuer := v.Gateway
	if issuer == "" {
		issuer = radiusDefault
	}
	if issuer != origin {
		return errors.New("different Radius gateway, sign in again")
	}
	return nil
}

func (c *client) radiusLogin(
	ctx context.Context,
	out io.Writer,
	manual func() (string, error),
	device bool,
) (Credential, error) {
	gateway, err := RadiusOrigin()
	if err != nil {
		return Credential{}, err
	}
	if device {
		return c.radiusDevice(ctx, gateway, out)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	endpoint, err := c.radiusDiscovery(ctx, gateway)
	if err != nil {
		return Credential{}, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:1456")
	if err != nil {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return Credential{}, err
		}
	}
	defer func() { _ = ln.Close() }()
	a := authorization{
		state: uuid.NewString(), verifier: oauth2.GenerateVerifier(),
		redirect: url.URL{Scheme: "http", Host: ln.Addr().String(), Path: "/oauth/callback"},
	}
	endpoint.RawQuery = url.Values{
		"response_type": {"code"}, "client_id": {radiusClient}, "redirect_uri": {a.redirect.String()},
		"scope": {radiusScope}, "code_challenge": {oauth2.S256ChallengeFromVerifier(a.verifier)},
		"code_challenge_method": {"S256"}, "handoff": {"url"}, "state": {a.state},
	}.Encode()
	if err := c.showLogin(out, endpoint.String(), ""); err != nil {
		return Credential{}, err
	}
	code, err := a.redirectCode(ctx, ln, manual)
	if err != nil {
		return Credential{}, err
	}
	return c.radiusToken(ctx, gateway, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {radiusClient}, "redirect_uri": {a.redirect.String()},
		"code_verifier": {a.verifier}, "code": {code},
	})
}

func (c *client) radiusDiscovery(ctx context.Context, gateway string) (*url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gateway+"/v1/oauth", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var discovery struct{ AuthorizationEndpoint string }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&discovery) != nil {
		return nil, fmt.Errorf("invalid Radius OAuth discovery response (HTTP %d)", resp.StatusCode)
	}
	endpoint, err := url.Parse(discovery.AuthorizationEndpoint)
	if err != nil || !validRadiusURL(endpoint) {
		return nil, errors.New("invalid Radius authorization endpoint")
	}
	return endpoint, nil
}

func (c *client) radiusDevice(ctx context.Context, gateway string, out io.Writer) (Credential, error) {
	form := url.Values{"client_id": {radiusClient}, "scope": {radiusScope}}
	var d deviceCode
	status, err := c.post(ctx, gateway+"/v1/oauth/device", deviceForm, form.Encode(), &d)
	if err != nil {
		return Credential{}, err
	}
	link, err := url.Parse(d.Verification)
	if err != nil || !validRadiusURL(link) || status != http.StatusOK || d.Code == "" || d.User == "" ||
		d.Expires <= 0 {
		return Credential{}, errors.New("invalid Radius device authorization")
	}
	if err := c.showLogin(out, link.String(), d.User); err != nil {
		return Credential{}, err
	}
	t, err := c.pollDevice(ctx, d, radiusClient, gateway+"/v1/oauth/token")
	if err != nil {
		return Credential{}, err
	}
	return radiusCredential(gateway, t)
}

func (c *client) radiusToken(ctx context.Context, gateway string, form url.Values) (Credential, error) {
	var t token
	status, err := c.post(ctx, gateway+"/v1/oauth/token", deviceForm, form.Encode(), &t)
	if err != nil {
		return Credential{}, err
	}
	if status != http.StatusOK || t.Error != "" {
		return Credential{}, fmt.Errorf("token request for Radius failed (HTTP %d)", status)
	}
	return radiusCredential(gateway, t)
}

func radiusCredential(gateway string, t token) (Credential, error) {
	if t.Access == "" || t.Refresh == "" || t.Expires <= 0 || int64(t.Expires) > int64((1<<63-1)/time.Second) {
		return Credential{}, errors.New("invalid Radius OAuth credential")
	}
	return Credential{
		Type: "oauth", Gateway: gateway, Access: t.Access, Refresh: t.Refresh, Scope: t.Scope,
		Expires: time.Now().Add(time.Duration(t.Expires)*time.Second - time.Minute).UnixMilli(),
	}, nil
}
