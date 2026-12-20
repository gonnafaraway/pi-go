package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
)

func strictModel(string, string) (catalog.Model, bool) {
	return catalog.Model{Compat: &catalog.Compatibility{StrictMode: new(true), StrictTools: true}}, true
}

func TestClaudeStrictLimitRetry(t *testing.T) {
	fixtures := protocolFixtures(t)
	for _, api := range []string{"anthropic-messages", bedrock.API} {
		t.Run(api, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				// Requests two and three relax just the preferred schema.
				want := 2
				if n == 2 || n == 3 {
					want = 1
				}
				if got := strings.Count(string(data), `"strict":true`); got != want {
					t.Errorf("request %d got %d strict tools, want %d", n, got, want)
				}
				if n == 1 {
					if api == bedrock.API {
						w.Header().Set("X-Amzn-Errortype", "ValidationException:400")
						http.Error(w, `{"message":"Too many strict tools (21)"}`, 400)
					} else {
						http.Error(
							w,
							`{"error":{"type":"invalid_request_error","message":"The compiled grammar is too large"}}`,
							400,
						)
					}
					return
				}
				_, _ = io.WriteString(w, fixtures[api].reply)
			}))
			defer server.Close()
			c := Client{
				API:     api,
				Model:   "claude",
				BaseURL: server.URL,
				HTTP:    server.Client(),
				Key:     "fixture",
				Retry:   new(RetryControl),
				Lookup:  strictModel,
			}
			tools := []agent.Tool{samplingTool("prefer"), samplingTool("require")}
			tools[1].Name = "required"
			for _, id := range []string{"one", "one", "two"} {
				c.SessionID = id
				m, err := c.Complete(t.Context(), nil, tools, nil)
				if err != nil || len(m.Content) != 1 || m.Content[0].Text != "ok" {
					t.Fatal(m, err)
				}
			}
			if calls.Load() != 4 || !prefersStrict(tools[0]) || c.Retry.overStrictLimit("two") {
				t.Fatal(calls.Load(), tools)
			}
		})
	}
}

func TestClaudeStrictLimitGuard(t *testing.T) {
	const detail = `{"error":{"type":"invalid_request_error","message":"Schemas contains too many parameters with union types (20)"}}`
	for _, tc := range []struct {
		name              string
		status            int
		detail            string
		require, disabled bool
		want              int32
	}{
		{"repeated rejection", 400, detail, false, false, 2},
		{"disabled retries", 400, detail, false, true, 1},
		{"required schema", 400, detail, true, false, 1},
		{"wrong status", 403, detail, false, false, 1},
		{"unrelated rejection", 400, strings.Replace(detail, "invalid_request_error", "authentication_error", 1), false, false, 1},
		{"different limit", 400, `{"error":{"type":"invalid_request_error","message":"input too large"}}`, false, false, 1},
		{"stream already started", 200, "data: " + detail + "\n\n", false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.detail)
			}))
			defer server.Close()
			c := Client{
				API:          "anthropic-messages",
				BaseURL:      server.URL,
				HTTP:         server.Client(),
				Lookup:       strictModel,
				DisableRetry: tc.disabled,
			}
			tool := samplingTool("prefer")
			if tc.require {
				tool = samplingTool("require")
			}
			_, err := c.Complete(t.Context(), nil, []agent.Tool{tool}, nil)
			if calls.Load() != tc.want || (tc.status != 200 && err == nil) {
				t.Fatal(calls.Load(), err)
			}
		})
	}
}

func TestBedrockStrictChoice(t *testing.T) {
	c := Client{API: bedrock.API}
	c.Bedrock.ToolChoice = "none"
	body := object{}
	if err := c.addFunctionTools(
		body,
		[]agent.Tool{samplingTool("require")},
		catalog.Model{},
	); err != nil ||
		len(body) != 0 {
		t.Fatal(err, body)
	}
	c.Bedrock.ToolChoice = "any"
	meta, _ := strictModel("", "")
	if err := c.addFunctionTools(body, []agent.Tool{samplingTool("require")}, meta); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(body)
	if !strings.Contains(string(raw), `"toolChoice":{"any":{}}`) || !strings.Contains(string(raw), `"strict":true`) {
		t.Fatal(string(raw))
	}
}
