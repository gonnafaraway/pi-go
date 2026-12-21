package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

type responseTransport func(*http.Request) (*http.Response, error)

func (f responseTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func eventResponse(status int, data string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprint(status),
		Body:       io.NopCloser(strings.NewReader(data)),
		Header:     make(http.Header),
	}
}

const finalResponse = `data: {"sequence_number":2,"type":"response.completed","response":{"id":"resp_one","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}` + "\n\n"

func TestStoredPrefixFallbackAndIsolation(t *testing.T) {
	var inputs []int
	var ids []any
	transport := responseTransport(func(r *http.Request) (*http.Response, error) {
		defer func() { _ = r.Body.Close() }()
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if body["type"] != nil || body["store"] != true || body["prompt_cache_key"] == nil {
			t.Errorf("unexpected options %v", body)
		}
		inputs = append(inputs, len(body["input"].([]any)))
		ids = append(ids, body["previous_response_id"])
		if len(inputs) == 2 {
			return eventResponse(400, `{"error":{"code":"previous_response_not_found"}}`), nil
		}
		return eventResponse(200, finalResponse), nil
	})
	c := Client{
		Provider:      "openai",
		API:           "openai-responses",
		BaseURL:       openAIBase,
		HTTP:          &http.Client{Transport: transport},
		Model:         "test",
		PromptCaching: true,
		Responses:     new(ResponseSession),
	}
	ask := agent.Message{Role: "user", Content: agent.Text("question")}
	history := []agent.Message{ask}
	for i := range 4 {
		if i == 2 {
			c.Key = "changed"
		}
		if i == 3 {
			c.System = "different policy"
		}
		reply, err := c.Complete(t.Context(), history, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		history = append(history, reply, ask)
	}
	if fmt.Sprint(inputs) != "[1 1 3 5 7]" || ids[1] != "resp_one" || ids[2] != nil || ids[3] != nil || ids[4] != nil {
		t.Fatal(inputs, ids)
	}
}

func TestResumeBySequence(t *testing.T) {
	var calls int
	const partial = `data: {"sequence_number":1,"type":"response.output_text.delta","output_index":0,"delta":"ok"}` + "\n\n"
	transport := responseTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			defer func() { _ = r.Body.Close() }()
			var body object
			if err := json.NewDecoder(r.Body).
				Decode(&body); err != nil || body["background"] != true ||
				r.Method != "POST" {
				t.Errorf("invalid create: %v", err)
			}
			return eventResponse(
				200,
				`data: {"sequence_number":0,"type":"response.created","response":{"id":"resp_one"}}`+"\n\n"+partial,
			), nil
		}
		if r.Method != "GET" || r.URL.Path != "/v1/responses/resp_one" || r.URL.Query().Get("starting_after") != "1" ||
			r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("wrong resume %s", r.URL)
		}
		return eventResponse(200, partial+finalResponse), nil
	})
	c := Client{
		Key:       "key",
		Provider:  "openai",
		API:       "openai-responses",
		BaseURL:   openAIBase,
		HTTP:      &http.Client{Transport: transport},
		Model:     "test",
		Responses: &ResponseSession{Background: true},
	}
	ctx, task := metrics.Start(t.Context(), "", nil)
	var got string
	_, err := c.Complete(
		ctx,
		[]agent.Message{{Role: "user", Content: agent.Text("go")}},
		nil,
		func(text string) { got += text },
	)
	if err != nil || calls != 2 || got != "ok" || task.Finish(true, nil, nil).Recoveries != 1 {
		t.Fatal(err, calls, got)
	}
}

func TestNoImplicitStorageOrCache(t *testing.T) {
	c := Client{Provider: "openai", API: "openai-responses", BaseURL: openAIBase}
	for _, base := range []string{openAIBase, "https://other.invalid"} {
		c.BaseURL = base
		_, raw, err := c.payload(nil, nil, catalog.Model{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "prompt_cache_key") || !strings.Contains(string(raw), `"store":false`) {
			t.Fatal(string(raw))
		}
		c.Responses = new(ResponseSession)
		c.PromptCaching = true
	}
	c.Provider = "anthropic"
	c.API = "anthropic-messages"
	c.BaseURL = "https://api.anthropic.com/v1"
	_, raw, err := c.payload(nil, nil, catalog.Model{})
	if err != nil || !strings.Contains(string(raw), `"cache_control":{"type":"ephemeral"}`) {
		t.Fatal(string(raw), err)
	}
}
