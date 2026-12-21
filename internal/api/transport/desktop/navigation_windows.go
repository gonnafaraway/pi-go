package desktop

import (
	"net/url"
	"strings"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

type documentPolicy struct {
	origin    string
	loginPath string
}

// While signing in, only the check document may load. Once connected,
// normal pages stay on that Pi and cannot return to the sign-in document.
func (p documentPolicy) allows(address string) bool {
	if address == "about:blank" {
		return p.origin == ""
	}
	u, err := url.Parse(address)
	if err != nil || p.origin == "" || u.User != nil || !strings.EqualFold(u.Scheme+"://"+u.Host, p.origin) {
		return false
	}
	if p.loginPath != "" {
		return u.EscapedPath() == p.loginPath && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
	}
	return u.Path != checkPath && u.Path != legacyCheckPath
}

func (w *window) restrictDocuments() {
	w.browser.WebResourceRequestedCallback = func(r *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		address, err := r.GetUri()
		if err == nil && w.documents.allows(address) {
			return
		}
		denied, err := w.browser.Environment().CreateWebResourceResponse(
			[]byte("This document is unavailable in Pi Roam."), 403, "Forbidden",
			"Content-Type: text/plain\r\nCache-Control: no-store",
		)
		if err != nil {
			w.post(wmRefused)
			return
		}
		defer func() { _ = denied.Release() }()
		if err := args.PutResponse(denied); err != nil {
			w.post(wmRefused)
		}
	}
	w.browser.AddWebResourceRequestedFilter("*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_DOCUMENT)
}
