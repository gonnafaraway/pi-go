// Package httpclient builds HTTP clients for authenticated provider requests.
package httpclient

import (
	"net/http"
	"time"
)

// New leaves redirects to the caller so credentials never follow a redirect.
func New(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
