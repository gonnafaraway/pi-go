package oauth

import (
	"errors"
	"strings"
	"testing"
)

func TestLoginLinkPolicy(t *testing.T) {
	for link, want := range map[string]bool{
		codexVerificationURL:                                             true,
		codexVerificationURL + "?next=other":                             false,
		"https://openrouter.ai/auth?callback_url=http%3A%2F%2F127.0.0.1": true,
		"https://auth.kimi.com/confirm":                                  true, "https://github.com/login/device": true,
		"http://github.com/login/device": false, "https://github.com@evil.example/login/device": false,
		"https://github.com:123/login/device": false, "https://github.com/login/device/other": false,
		"file:///test": false, "https://auth.kimi.com.evil.example": false,
	} {
		calls := 0
		c := client{openURL: func(arg string) error {
			calls++
			if arg != link {
				t.Fatal(arg)
			}
			return errors.New("test")
		}}
		var out strings.Builder
		if err := c.showLogin(
			&out,
			link,
			"code",
		); err != nil || (calls == 1) != want || !strings.Contains(out.String(), link) ||
			strings.Contains(out.String(), "above") != want {
			t.Fatal(link, out.String(), calls, err)
		}
		c.openURL = nil
		if err := c.showLogin(&out, link, ""); err != nil || calls > 1 {
			t.Fatal(link, err)
		}
	}
}

func TestMCPBrowserLinks(t *testing.T) {
	link := "https://identity.example/authorize?response_type=code&code_challenge_method=S256&state=x&client_id=client&code_challenge=c&redirect_uri=http%3A%2F%2F127.0.0.1%3A5987%2Fcallback"
	if !validMCPLogin(link) || trustedLogin(link) {
		t.Fatal("MCP links must stay separate from provider sign-in")
	}
	for _, input := range []string{
		strings.Replace(link, "https://", "http://", 1),
		strings.Replace(link, "identity.example", "name@identity.example", 1),
		strings.Replace(link, "127.0.0.1", "example.test", 1),
		strings.Replace(link, "S256", "plain", 1),
		strings.Replace(link, "https:", "file:", 1),
		link + "#code", link + "\n", "https://identity.example/",
	} {
		if validMCPLogin(input) {
			t.Fatal("accepted invalid sign-in link")
		}
	}
}
