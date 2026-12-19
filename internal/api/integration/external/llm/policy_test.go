package llm

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestRetryAfter(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for value, want := range map[string]time.Duration{"1.5": 1500 * time.Millisecond, "-1": 0, "NaN": 0, "": 0, now.Add(20 * time.Second).Format(http.TimeFormat): 20 * time.Second} {
		if got := retryAfter(http.Header{"Retry-After": []string{value}}, now); got != want {
			t.Fatal(value, got, want)
		}
	}
	c := Client{
		Policy: &RetryPolicy{
			MaxRetries:    3,
			BaseDelay:     2 * time.Second,
			MaxAgentDelay: 5 * time.Second,
			MaxRetryDelay: time.Minute,
		},
	}
	for i, want := range []time.Duration{2 * time.Second, 4 * time.Second, 5 * time.Second} {
		d, n, ok := c.RetryDelay(&statusError{status: 503}, i+1)
		if !ok || n != 3 || d != want {
			t.Fatal(d, n, ok)
		}
	}
	for _, err := range []error{&statusError{status: 429, delay: 6 * time.Second}, &statusError{status: 403}, errors.New("other")} {
		if _, _, ok := c.RetryDelay(err, 1); ok {
			t.Fatal(err)
		}
	}
}
