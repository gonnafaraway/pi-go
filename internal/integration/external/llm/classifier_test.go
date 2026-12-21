package llm_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

func classification() pi.ClassifierContext {
	return pi.ClassifierContext{
		State:  map[string]any{"status": "ok"},
		Images: []pi.Block{{Type: "image", MIMEType: "image/png", Data: "YQ=="}},
		Questions: map[string]pi.ClassifierQuestion{
			"__proto__": {
				Type:         "bool",
				Instructions: "passed?",
				Criteria:     map[string]string{"true": "passed", "false": "failed"},
			},
			"category": {Type: "choice", Criteria: map[string]string{"a": "first", "b": "second"}},
			"rating":   {Type: "score", Levels: []string{"low", "high"}},
		},
	}
}

func TestClassifierProtocols(t *testing.T) {
	const system = `{"id":"sys","answers":{"__proto__":{"type":"noul","noul":0},"category":{"type":"choice","choice":"a","confidence":1,"probabilities":{"a":1,"b":0}},"rating":{"type":"score","score":0,"confidence":0}},"usage":{"input_tokens":8,"input_tokens_details":{"cached_tokens":5,"cache_write_tokens":6},"is_byok":false,"cost":0.04}}`
	const decisions = `{"answers":[{"type":"score","name":"rating","score":0,"confidence":0},{"name":"category","type":"choice","choice":"a","confidence":1,"probabilities":[{"value":"a","probability":1}]},{"name":"__proto__","type":"predicate","probability":0}],"usage":{"input_tokens":8}}`
	canonical := strings.ReplaceAll(strings.ReplaceAll(system, "noul", "bool"), `"bool":0`, `"probability":0`)
	canonical = strings.Replace(canonical, `"input_tokens":8`, `"input":8`, 1)
	for _, tc := range []struct{ provider, id, path, marker, reply string }{
		{"openai", "gpt-6-luna", "/decisions", "True means: passed", decisions},
		{"radius", "clef", "/decision", `"sessionId":"s"`, canonical},
		{"typesafe", "jev-latest", "/systemone", "data_base64", system},
		{"openrouter", "~liquid/d1-latest", "/systemone", "image_url", system},
		{"cloudflare-workers-ai", "@cf/cloudflare/clef", "/run", `"images":["data:image/png;base64,YQ=="]`, `{"success":true,"result":` + system + "}"},
		{"cloudflare-workers-ai", "typesafe/jev", "/run", "data_base64", `{"success":true,"result":{"state":"Completed","result":` + system + "}}"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if r.URL.Path != tc.path || !strings.Contains(string(body), tc.marker) ||
					!strings.Contains(string(body), tc.id) {
					t.Error(r.URL, string(body))
				}
				if (r.Header.Get("TypeSafe-Danger-Zone-Images") == "true") != (tc.provider == "typesafe") {
					t.Error("wrong opt-in")
				}
				_, _ = fmt.Fprint(w, tc.reply)
			}))
			defer srv.Close()
			c := pi.Client{HTTP: srv.Client(), BaseURL: srv.URL, Provider: tc.provider, Model: tc.id, Key: "test"}
			input := classification()
			res, err := c.Classify(t.Context(), input, pi.ClassifierOptions{SessionID: "s"})
			if err != nil || len(res.Answers) != 3 || res.Usage == nil || res.Usage.TotalTokens != 8 {
				t.Fatalf("%+v %v", res, err)
			}
			if *res.Answers["__proto__"].Probability != 0 || *res.Answers["rating"].Score != 0 ||
				res.Answers["category"].Probabilities["a"] != 1 ||
				input.Questions["__proto__"].Type != "bool" {
				t.Fatal(res)
			}
			if tc.provider == "openrouter" &&
				(res.Usage.Cost.Total != 0.04 || res.Usage.CacheWrite != 3 || res.Usage.Input != 0) {
				t.Fatal(res.Usage)
			}
		})
	}
}

func TestInvalidDecisions(t *testing.T) {
	for _, tc := range []struct {
		api, body string
		status    int
	}{
		{"pi-decision", `{"answers":{"__proto__":{"type":"bool","probability":1.2}}}`, 200},
		{"openai-decisions", `{"answers":[{"name":"__proto__","type":"refusal"}],"usage":{"input_tokens":10}}`, 200},
		{"openai-decisions", "<html>timeout</html>", 504},
		{"typesafe-system-one", `{"answers":{"__proto__":{"type":"noul","noul":null}}}`, 200},
		{"cloudflare-workers-ai-system-one", `{"result":{"state":"Queued"}}`, 200},
	} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.body)
		}))
		c := pi.Client{HTTP: srv.Client(), API: tc.api, Model: "custom", Key: "test", BaseURL: srv.URL}
		input := classification()
		delete(input.Questions, "rating")
		delete(input.Questions, "category")
		res, err := c.Classify(t.Context(), input, pi.ClassifierOptions{})
		srv.Close()
		if err == nil || res.StopReason != "error" || len(res.Answers) != 0 || calls.Load() != 1 {
			t.Fatal(res, err)
		}
		if strings.Contains(tc.body, "refusal") && (res.Usage == nil || res.Usage.Input != 10) {
			t.Fatal(res)
		}
		if tc.status == 504 && strings.Contains(err.Error(), "html") {
			t.Fatal(err)
		}
	}
}

func TestClassifierRejectsImagesBeforeUpload(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer srv.Close()
	c := pi.Client{HTTP: srv.Client(), Provider: "openai", Model: "gpt-6-luna", BaseURL: srv.URL, Key: "test"}
	input := classification()
	for len(input.Images) < 129 {
		input.Images = append(input.Images, input.Images[0])
	}
	if _, err := c.Classify(t.Context(), input, pi.ClassifierOptions{}); err == nil {
		t.Fatal("accepted 129 images")
	}
	c.Provider, c.Model = "github-copilot", "microsoft-decision-1"
	if _, err := c.Classify(t.Context(), classification(), pi.ClassifierOptions{}); err == nil || calls.Load() != 0 {
		t.Fatal("uploaded to text-only model")
	}
}
