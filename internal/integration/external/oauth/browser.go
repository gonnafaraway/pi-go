package oauth

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

func trustedLogin(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.User != nil || u.Scheme != "https" || u.Port() != "" || strings.ContainsAny(link, "\r\n\\") {
		return false
	}
	switch strings.ToLower(u.Host) {
	case "radius.pi.dev", "pi.dev":
		return u.Path == "/authorize" || u.Path == "/oauth/authorize" || u.Path == "/device"
	case "accounts.x.ai":
		return u.Path == "/oauth2/device"
	case "auth.meta.com":
		return strings.TrimSuffix(u.Path, "/") == "/oauth/device"
	case "accounts.google.com":
		return u.Path == "/o/oauth2/v2/auth"
	case "claude.ai":
		return u.Path == "/oauth/authorize"
	case "openrouter.ai":
		return u.Path == "/auth"
	case "auth.openai.com":
		return link == codexVerificationURL ||
			u.Path == "/api/accounts/authorize" && u.Query().Get("client_id") == "dynamic_agent_client" &&
				u.Query().Get("redirect_uri") == chatGPTRedirect
	case "github.com":
		return u.Path == "/login/device"
	case "kimi.com", "www.kimi.com", "auth.kimi.com":
		return true
	}
	return false
}

func (c *client) showLogin(out io.Writer, link, code string) error {
	if _, err := fmt.Fprintln(out, link); err != nil {
		return err
	}
	if code != "" {
		if _, err := fmt.Fprintf(out, "Code %q\n", code); err != nil {
			return err
		}
	}
	if c.openURL != nil && trustedLogin(link) {
		if err := c.openURL(link); err != nil {
			_, err = fmt.Fprintln(out, "Open the sign-in link above in your browser.")
			return err
		}
	}
	return nil
}

// OpenBrowser invokes the system URL handler without a command shell.
func OpenBrowser(link string) error {
	if !trustedLogin(link) {
		return errors.New("unrecognized sign-in link")
	}
	return launch(link)
}

// OpenMCPBrowser is only for explicit sign-in to a configured MCP server.
// Unlike built-in providers, its authorization host comes from discovery.
func OpenMCPBrowser(link string) error {
	if !validMCPLogin(link) {
		return errors.New("invalid MCP sign-in link")
	}
	return launch(link)
}

func validMCPLogin(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Fragment != "" || strings.ContainsAny(link, "\r\n\\") {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") == "" || q.Get("state") == "" || q.Get("client_id") == "" {
		return false
	}
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || redirect.Scheme != "http" || redirect.User != nil || redirect.Port() == "" ||
		redirect.Fragment != "" || redirect.RawQuery != "" {
		return false
	}
	switch redirect.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}
