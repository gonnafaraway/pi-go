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
