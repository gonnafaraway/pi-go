package desktop

import "testing"

func TestDocumentPolicy(t *testing.T) {
	const home = "http://127.0.0.1:4189"
	login := documentPolicy{origin: home, loginPath: checkPath}
	ready := documentPolicy{origin: home}
	for _, tc := range []struct {
		policy documentPolicy
		url    string
		want   bool
	}{
		{documentPolicy{}, "about:blank", true},
		{documentPolicy{}, home + "/", false},
		{login, home + checkPath, true},
		{login, home + legacyCheckPath, false},
		{login, home + checkPath + "?test", false},
		{login, home + checkPath + "#test", false},
		{documentPolicy{origin: home, loginPath: legacyCheckPath}, home + legacyCheckPath, true},
		{ready, home + "/_pi-roam/%73igned-in", false},
		{ready, home + legacyCheckPath, false},
		{login, home + "/_p4/%73igned-in", false},
		{login, home + "/elsewhere", false},
		{login, "http://127.0.0.1:4190" + checkPath, false},
		{ready, home + checkPath + "?debug", false},
		{ready, home + "/projects/1", true},
		{ready, "http://127.0.0.1:4190/", false},
		{ready, "http://user@127.0.0.1:4189/", false},
		{ready, "https://127.0.0.1:4189/", false},
	} {
		if got := tc.policy.allows(tc.url); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}
