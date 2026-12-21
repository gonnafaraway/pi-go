//go:build livebench

package acceptance_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
	"github.com/gonnafaraway/pi-go/internal/service/inference"
)

// llama.cpp generates the actual text and usage. This loopback-only transport
// adds the provider state, event cursors and replay that llama.cpp lacks.
// It constructs new requests and never forwards API credentials.
type liveBridge struct {
	local               llm.Client
	prefix              []any
	previous            string
	events              [][]byte
	cursor              int
	posts, gets, deltas int
	hint                string
}

func (b *liveBridge) post(ctx context.Context, path string, body map[string]any) (*http.Response, error) {
	body["model"] = b.local.Model
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.local.BaseURL+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return b.local.HTTP.Do(req)
}

func (b *liveBridge) generate(ctx context.Context, body map[string]any) ([][]byte, error) {
	input, ok := body["input"].([]any)
	if !ok {
		return nil, fmt.Errorf("missing response input")
	}
	if id, ok := body["previous_response_id"].(string); ok {
		if id == "" || id != b.previous || len(input) != 1 {
			return nil, fmt.Errorf("incorrect continuation")
		}
		b.deltas++
		input = append(b.prefix, input...)
	}
	delete(body, "previous_response_id")
	delete(body, "type")
	body["input"] = input
	body["max_output_tokens"] = 64
	body["stream"] = true
	resp, err := b.post(ctx, "/responses", body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("llama.cpp responses: %s", resp.Status)
	}
	scanner := bufio.NewScanner(resp.Body)
	var events [][]byte
	var text strings.Builder
	var id string
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return nil, err
		}
		if event["type"] == "response.output_text.delta" {
			delta, ok := event["delta"].(string)
			if !ok {
				return nil, fmt.Errorf("non-text response delta")
			}
			text.WriteString(delta)
		}
		if event["type"] == "response.completed" {
			result, _ := event["response"].(map[string]any)
			id, _ = result["id"].(string)
		}
		event["sequence_number"] = len(events)
		encoded, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		events = append(events, encoded)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if text.Len() == 0 || id == "" {
		return nil, fmt.Errorf("missing real model response")
	}
	b.previous = id
	b.prefix = append(
		input,
		map[string]any{
			"type":    "message",
			"role":    "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": text.String()}},
		},
	)
	return events, nil
}

func eventStream(events [][]byte) *http.Response {
	var stream bytes.Buffer
	for _, event := range events {
		fmt.Fprintf(&stream, "data: %s\n\n", event)
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(&stream)}
}

func (b *liveBridge) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodGet {
		b.gets++
		if req.URL.Path != "/v1/responses/"+b.previous ||
			req.URL.Query().Get("starting_after") != strconv.Itoa(b.cursor) ||
			req.URL.Query().Get("stream") != "true" {
			return nil, fmt.Errorf("wrong recovery cursor")
		}
		// Include the last event again to check de-duplication.
		return eventStream(b.events[b.cursor:]), nil
	}
	defer func() { _ = req.Body.Close() }()
	b.posts++
	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	if req.URL.Path == "/v1/messages" {
		control, _ := body["cache_control"].(map[string]any)
		if control["type"] != "ephemeral" {
			return nil, fmt.Errorf("missing Anthropic hint")
		}
		return b.post(req.Context(), "/messages", body)
	}
	key, _ := body["prompt_cache_key"].(string)
	if key == "" || b.hint != "" && key != b.hint || body["store"] != true || body["background"] != true {
		return nil, fmt.Errorf("storage, background or cache options missing")
	}
	b.hint = key
	events, err := b.generate(req.Context(), body)
	if err != nil {
		return nil, err
	}
	if b.posts == 1 {
		for i, event := range events {
			if bytes.Contains(event, []byte(`"type":"response.output_text.delta"`)) {
				b.events, b.cursor = events, i
				return eventStream(events[:i+1]), nil
			}
		}
		return nil, fmt.Errorf("no delta to interrupt")
	}
	return eventStream(events), nil
}

func TestLiveProviderProtocols(t *testing.T) {
	for _, port := range []int{19161, 19162} {
		c := liveClient(port)
		t.Run(c.Model, func(t *testing.T) {
			bridge := &liveBridge{local: c}
			c.HTTP = &http.Client{Transport: bridge, Timeout: 45 * time.Second}
			c.Provider = "openai"
			c.BaseURL = "https://api.openai.com/v1"
			c.API = "openai-responses"
			c.PromptCaching = true
			c.Responses = &llm.ResponseSession{Background: true}
			var history []agent.Message
			for _, prompt := range []string{"Reply with only this exact text: blue green red yellow white black", "Reply with just the word READY"} {
				history = append(history, agent.Message{Role: "user", Content: agent.Text(prompt)})
				var visible strings.Builder
				answer, err := c.Complete(t.Context(), history, nil, func(s string) { visible.WriteString(s) })
				if err != nil {
					t.Fatal(err)
				}
				if len(answer.Content) != 1 || visible.String() != answer.Content[0].Text || visible.Len() == 0 ||
					answer.Usage == nil {
					t.Fatalf("bad replay %q", visible.String())
				}
				if len(history) == 1 && visible.String() != "blue green red yellow white black" {
					t.Fatalf("unexpected answer %q", visible.String())
				}
				history = append(history, answer)
			}
			if bridge.posts != 2 || bridge.gets != 1 || bridge.deltas != 1 {
				t.Fatalf("%d creates, %d resumes, %d continuations", bridge.posts, bridge.gets, bridge.deltas)
			}
			c.Provider = "anthropic"
			c.BaseURL = "https://api.anthropic.com/v1"
			c.API = "anthropic-messages"
			var reads int
			for range 2 {
				answer, err := c.Complete(t.Context(), history[:1], nil, nil)
				if err != nil || len(answer.Content) == 0 || answer.Usage == nil {
					t.Fatal(err)
				}
				reads = answer.Usage.CacheRead
			}
			if reads == 0 {
				t.Fatal("no local KV reuse")
			}
			t.Logf(
				"one resumed stream, one incremental follow-up, %d cached prompt tokens from the local messages endpoint",
				reads,
			)
		})
	}
}

func TestLiveDesktopSocket(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("PI_PROVIDER", "openai-codex")
	t.Setenv("PI_MODEL", "gpt-6.2-sol")
	claim := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"example"}}`),
	)
	key := "test." + claim + ".fixture"
	t.Setenv("PI_CODEX_ACCESS_TOKEN", key)
	for _, port := range []int{19161, 19162} {
		local := liveClient(port)
		t.Run(local.Model, func(t *testing.T) {
			var dials, turns atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var upgrader websocket.Upgrader
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = conn.Close() }()
				dials.Add(1)
				b := liveBridge{local: local}
				for {
					var body map[string]any
					if err := conn.ReadJSON(&body); err != nil {
						return
					}
					events, err := b.generate(r.Context(), body)
					if err != nil {
						t.Error(err)
						return
					}
					turns.Add(1)
					for _, event := range events {
						if err := conn.WriteMessage(websocket.TextMessage, event); err != nil {
							return
						}
					}
				}
			}))
			defer server.Close()
			f := coding.Factory{NewClient: func(o config.InferenceSettings) *llm.Client {
				o.BaseURL = server.URL
				o.Key = key
				o.Token = nil
				o.Transport = "auto"
				return inference.NewClient(o)
			}}
			w, err := f.OpenWorkspace(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = w.Close() }()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			for i, want := range []int32{1, 1, 2} {
				if i == 2 {
					if err := w.Reset(); err != nil {
						t.Fatal(err)
					}
				}
				var visible strings.Builder
				err := w.Prompt(ctx, "Reply with just the word READY", "", false, func(e agent.Event) {
					if e.Type == "message_update" {
						visible.WriteString(e.Delta)
					}
				})
				if err != nil || visible.Len() == 0 || dials.Load() != want || turns.Load() != int32(i+1) {
					t.Fatalf("turn %d: %s, dials %d, err %v", i, visible.String(), dials.Load(), err)
				}
			}
		})
	}
}
