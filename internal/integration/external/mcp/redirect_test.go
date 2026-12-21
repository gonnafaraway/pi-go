package mcp

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPastedRedirectValidation(t *testing.T) {
	server := authServer{RequireIssuer: true, Issuer: "https://identity.test"}
	cb, err := url.Parse("http://127.0.0.1:8765/callback")
	if err != nil {
		t.Fatal(err)
	}
	link := cb.String() + "?state=s&code=private&iss=https%3A%2F%2Fidentity.test"
	for _, input := range []string{
		strings.Replace(link, "127.0.0.1", "localhost", 1),
		strings.Replace(link, "http:", "https:", 1),
		strings.Replace(link, "/callback", "/other", 1),
		strings.Replace(link, "state=s", "state=x", 1),
		strings.Replace(link, "identity.test", "somewhere.test", 1),
		strings.Replace(link, "127.0.0.1", "name@127.0.0.1", 1),
		link + "&code=other", link + "&state=other", link + "&iss=extra", link + "#bad", link + "&error=denied",
	} {
		u, err := url.Parse(input)
		if err != nil {
			t.Fatal(err)
		}
		result, valid := checkRedirect(u, cb, "s", server)
		if valid && result.err == nil || result.code != "" ||
			result.err != nil && strings.Contains(result.err.Error(), "private") {
			t.Fatal("invalid redirect returned or exposed a code")
		}
	}
}

func TestBrowserOrPastedRedirect(t *testing.T) {
	const issuer = "https://identity.test"
	for _, mode := range []string{"browser", "paste", "cancel", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			ln, cb, err := (oauthSettings{}).listen()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ln.Close() }()
			ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
			defer stop()
			readDone := make(chan struct{})
			read := func(input context.Context) (string, error) {
				defer close(readDone)
				switch mode {
				case "browser":
					<-input.Done()
					return "", input.Err()
				case "cancel":
					return "", context.Canceled
				case "invalid":
					return "http://bad%/cb?code=private", nil
				}
				return cb.String() + "?" + url.Values{
					"state": {"s"},
					"iss":   {issuer},
					"code":  {"fixture-code"},
				}.Encode(), nil
			}
			code, err := awaitCallback(ctx, ln, cb, "s", authServer{Issuer: issuer, RequireIssuer: true}, func() error {
				if mode == "browser" {
					testCallback(t, ctx, cb.String(), "s", issuer, 200)
				}
				return nil
			}, read)
			select {
			case <-readDone:
			default:
				t.Fatal("pending reader outlived sign-in")
			}
			switch mode {
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case "invalid":
				if err == nil || strings.Contains(err.Error(), "private") {
					t.Fatal("invalid redirect")
				}
			default:
				if err != nil || code != "fixture-code" {
					t.Fatal(err)
				}
			}
		})
	}
}
