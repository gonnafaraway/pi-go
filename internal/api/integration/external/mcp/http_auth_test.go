package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type authScenario struct {
	Status int    `json:"status"`
	Header string `json:"header"`
	Repeat bool   `json:"repeat"`
}

func TestHTTPAuthMatchesPi(t *testing.T) {
	cases := []authScenario{
		{Status: 401},
		{Status: 403, Header: `Bearer error="insufficient_scope", scope="files"`},
		{Status: 403, Header: "Bearer error=insufficient_scope"},
		{Status: 403, Header: `Bearer error="access_denied"`},
		{Status: 401, Repeat: true},
		{Status: 502},
	}
	var original [][]string
	if root := os.Getenv("PI_TEST_PI_SOURCE"); root != "" {
		data, err := json.Marshal(cases)
		if err != nil {
			t.Fatal(err)
		}
		runner := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "mcp-auth.mjs")
		cmd := exec.CommandContext(t.Context(), "node", "--experimental-transform-types", runner, root, string(data))
		cmd.Stderr = os.Stderr
		raw, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &original); err != nil || len(original) != len(cases) {
			t.Fatal(err, string(raw))
		}
	}
	for i, tc := range cases {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			got := authorizationTrace(t, tc)
			want := []string{"token", "POST Bearer old"}
			if tc.Status == 401 || strings.Contains(tc.Header, "insufficient_scope") {
				want = append(want, fmt.Sprintf("refresh %d old", tc.Status), "token", "POST Bearer new")
			}
			if len(want) == 2 || tc.Repeat {
				want = append(want, "rejected")
			} else {
				want = append(want, "ok", "DELETE Bearer new")
			}
			if !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
			if original != nil && !slices.Equal(got, original[i]) {
				t.Fatalf("Go %v, upstream %v", got, original[i])
			}
		})
	}
}

func authorizationTrace(t *testing.T, tc authScenario) []string {
	t.Helper()
	var trace []string
	const endpoint = "https://fixture.invalid/mcp"
	token := "old"
	auth := AuthProvider{
		Token: func(context.Context) (string, error) { trace = append(trace, "token"); return token, nil },
		OnUnauthorized: func(_ context.Context, c UnauthorizedContext) error {
			if c.ServerURL != endpoint || !slices.Contains(c.WWWAuthenticate, tc.Header) {
				t.Error("wrong challenge")
			}
			trace = append(trace, fmt.Sprintf("refresh %d %s", c.StatusCode, c.Token))
			token = "new"
			return nil
		},
	}
	r, err := newRemote(config{URL: endpoint, auth: auth})
	if err != nil {
		t.Fatal(err)
	}
	var first string
	r.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		trace = append(trace, req.Method+" "+req.Header.Get("Authorization"))
		reply := &http.Response{StatusCode: 204, Body: http.NoBody, Header: make(http.Header)}
		if req.Method == "DELETE" {
			return reply, nil
		}
		data, err := io.ReadAll(req.Body)
		if err != nil || len(data) == 0 || first != "" && first != string(data) {
			t.Error("lost request body", err)
		}
		first = string(data)
		if token == "old" || tc.Repeat {
			reply.StatusCode = tc.Status
			reply.Header.Set("WWW-Authenticate", tc.Header)
			return reply, nil
		}
		reply.StatusCode = 200
		reply.Header.Set("Mcp-Session-Id", "fixture")
		reply.Body = io.NopCloser(
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`),
		)
		return reply, nil
	})
	var hello handshake
	if err := r.send(t.Context(), &request{ID: 1, Method: "initialize", Version: "2.0"}, &hello); err != nil {
		trace = append(trace, "rejected")
	} else {
		trace = append(trace, "ok")
	}
	r.close()
	return trace
}

func TestAuthFailureDoesNotSend(t *testing.T) {
	denied := errors.New("consent declined")
	_, err := Dial(t.Context(), Options{URL: "https://fixture.invalid", AuthProvider: AuthProvider{
		Token: func(context.Context) (string, error) { return "", denied },
	}})
	if !errors.Is(err, denied) {
		t.Fatal(err)
	}
}
