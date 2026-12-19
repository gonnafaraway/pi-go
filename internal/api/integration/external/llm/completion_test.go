package llm

import (
	"io"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func (c Client) openAI(history []agent.Message, tools []agent.Tool) (string, object) {
	meta, _ := catalog.Lookup(c.Provider, c.Model)
	return c.completions(history, tools, meta)
}

func readOpenAI(r io.Reader, delta func(string)) ([]agent.Block, error) {
	return completionStream(r, delta, &agent.Message{})
}

func completionStream(r io.Reader, delta func(string), m *agent.Message, listeners ...*updates) ([]agent.Block, error) {
	c := Client{Provider: m.Provider, Model: m.Model}
	if len(listeners) > 0 {
		c.updates = listeners[0]
	}
	return c.readCompletion(r, delta, m, catalog.Model{})
}

func TestCompletionReasoning(t *testing.T) {
	m := agent.Message{Provider: "deepseek", Model: "deepseek-flash", API: "openai-completions", Role: "assistant"}
	raw := `data: {"id":"abc","model":"deployed","choices":[{"delta":{"reasoning_content":"think ","reasoning":"duplicate"}}]}
data: {"choices":[{"delta":{"reasoning_text":"more","content":"answer"},"finish_reason":"stop"}]}
data: [DONE]`
	var text strings.Builder
	blocks, err := completionStream(strings.NewReader(raw), func(s string) { text.WriteString(s) }, &m)
	if err != nil || len(blocks) != 2 || blocks[0].ThinkingSignature != "reasoning_content" ||
		blocks[0].Thinking != "think more" ||
		blocks[1].Text != "answer" ||
		text.String() != "answer" ||
		m.ResponseID != "abc" ||
		m.ResponseModel != "deployed" {
		t.Fatal(blocks, text.String(), m, err)
	}
}

func TestReplayProviderReasoning(t *testing.T) {
	for _, tc := range []struct {
		provider string
		deltas   string
		check    func(*testing.T, object)
	}{
		{"github-copilot", `data: {"choices":[{"delta":{"reasoning":"why","reasoning_opaque":"a"}}]}
data: {"choices":[{"delta":{"reasoning_opaque":"b"}}]}`, func(t *testing.T, item object) {
			if item["reasoning"] != "why" || item["reasoning_opaque"] != "b" {
				t.Fatal(item)
			}
		}},
		{"opencode-go", `data: {"choices":[{"delta":{"reasoning":"why"}}]}`, func(t *testing.T, item object) {
			if item["reasoning_content"] != "why" || item["reasoning"] != nil {
				t.Fatal(item)
			}
		}},
		{"openrouter", `data: {"choices":[{"delta":{"reasoning":"why","reasoning_opaque":"discard","reasoning_details":[{"type":"reasoning.text","text":"he","index":0},{"type":"ignored"}]}}]}
data: {"choices":[{"delta":{"reasoning_details":[{"type":"reasoning.text","text":"llo","id":"a"},{"type":"reasoning.text","signature":"sig","index":0},{"type":"reasoning.text","text":"again","index":1},{"type":"reasoning.summary","summary":"a"},{"type":"reasoning.summary","summary":"b"},{"type":"reasoning.encrypted","data":"x"},{"type":"reasoning.encrypted","data":"y"}]}}]}`, func(t *testing.T, item object) {
			details, ok := item["reasoning_details"].([]object)
			if !ok || len(details) != 5 || details[0]["text"] != "hello" || details[0]["id"] != "a" || details[0]["signature"] != "sig" ||
				details[1]["text"] != "again" || details[2]["summary"] != "ab" || details[3]["data"] != "x" || details[4]["data"] != "y" ||
				item["reasoning"] != nil || item["reasoning_opaque"] != nil {
				t.Fatal(item)
			}
		}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			c := Client{Provider: tc.provider, Model: "test"}
			m := agent.Message{Provider: c.Provider, Model: c.Model, API: "openai-completions", Role: "assistant"}
			sse := tc.deltas + "\n" + `data: {"choices":[{"delta":{"content":"ok"}}]}` + "\ndata: [DONE]"
			blocks, err := completionStream(strings.NewReader(sse), func(string) {}, &m)
			if err != nil || len(blocks) != 2 {
				t.Fatal(blocks, err)
			}
			m.Content = blocks
			_, body := c.openAI([]agent.Message{m}, nil)
			tc.check(t, body["messages"].([]object)[1])
			c.Model = "other"
			_, body = c.openAI([]agent.Message{m}, nil)
			if item := body["messages"].([]object)[1]; len(item) != 2 || item["content"] != "ok" {
				t.Fatal(item)
			}
		})
	}
}

func TestCompletionUsage(t *testing.T) {
	for _, tc := range []struct {
		provider, fields    string
		read, write, reason int
		paid                bool
	}{
		{"deepseek", `"prompt_cache_hit_tokens":3,"cached_tokens":8,"reasoning_tokens":2`, 3, 0, 2, false},
		{"kimi-coding", `"cached_tokens":4,"completion_tokens_details":{"reasoning_tokens":1}`, 4, 0, 1, false},
		{"openrouter", `"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":1},"prompt_cache_hit_tokens":9,"cost":0.25,"is_byok":true,"cost_details":{"upstream_inference_cost":0.25}`, 0, 1, 0, true},
		{"openrouter", `"cost":0.5,"is_byok":false`, 0, 0, 0, true},
		{"openrouter", `"cost":0.5,"is_byok":true`, 0, 0, 0, false},
		{"other", `"cost":0.5,"is_byok":false`, 0, 0, 0, false},
	} {
		m := agent.Message{Provider: tc.provider}
		sse := `data: {"usage":{"prompt_tokens":12,"completion_tokens":4,` + tc.fields + "}}\ndata: [DONE]"
		_, err := completionStream(strings.NewReader(sse), func(string) {}, &m)
		u := m.Usage
		if err != nil || u == nil || u.TotalTokens != 16 || u.Input != 12-tc.read-tc.write || u.CacheRead != tc.read ||
			u.CacheWrite != tc.write ||
			u.Reasoning != tc.reason ||
			u.Output != 4 {
			t.Fatal(tc, u, err)
		}
		if (u.Cost != nil) != tc.paid || tc.paid && (!u.Cost.TotalFromProvider || u.Cost.Total != 0.5) {
			t.Fatal(tc, u.Cost)
		}
	}
}

func TestInterleavedCompletions(t *testing.T) {
	raw := `data: {"choices":[{"delta":{"tool_calls":[{"id":"call","function":{"name":"read","arguments":"{"}}]}}]}
data: {"choices":[{"delta":{"content":"ok","tool_calls":[{"index":3,"id":"call","function":{"name":"read","arguments":"}"}}]},"finish_reason":"tool_calls"}]}
data: [DONE]`
	b, err := readOpenAI(strings.NewReader(raw), func(string) {})
	if err != nil || len(b) != 2 || b[0].ID != "call" || b[0].Name != "read" || string(b[0].Arguments) != "{}" ||
		b[1].Text != "ok" {
		t.Fatal(b, err)
	}
	for _, bad := range []string{
		`{"choices":[{"finish_reason":"network_error"}]}`,
		`{"choices":[{"finish_reason":"bad_stop"}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":-1,"id":"x","function":{"name":"read"}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"x","function":{"name":"read"}},{"index":1,"id":"y"}]}}]}`,
	} {
		if b, err := readOpenAI(
			strings.NewReader("data: "+bad+"\ndata: [DONE]"),
			func(string) {},
		); err == nil ||
			len(b) > 0 {
			t.Fatal(bad, b, err)
		}
	}
}

func TestProviderThinkingSettings(t *testing.T) {
	for _, tc := range []struct {
		provider, id string
		check        func(object) bool
	}{
		{"deepseek", "deepseek-flash", func(b object) bool {
			return b["thinking"].(object)["type"] == "enabled" && b["reasoning_effort"] == "high"
		}},
		{"openrouter", "~deepseek/deepseek-flash-latest", func(b object) bool {
			return b["reasoning"].(object)["effort"] == "high" && b["reasoning_effort"] == nil
		}},
		{"zai", "glm-4.7", func(b object) bool {
			return b["thinking"].(object)["clear_thinking"] == false && b["reasoning_effort"] == nil
		}},
		{"qwen-token-plan", "deepseek-v4-flash-0731", func(b object) bool { return b["enable_thinking"] == true }},
		{"together", "deepseek-ai/DeepSeek-V4.1-Flash", func(b object) bool { return b["reasoning"].(object)["enabled"] == true }},
		{"baseten", "nvidia/NVIDIA-Nemotron-3.5-Super-VL-120B-A12B", func(b object) bool { return b["chat_template_args"].(object)["enable_thinking"] == true }},
	} {
		c := Client{Provider: tc.provider, Model: tc.id, Thinking: "high"}
		_, body := c.openAI([]agent.Message{{Role: "assistant", Content: agent.Text("previous")}}, nil)
		if !tc.check(body) || body["stream_options"] == nil {
			t.Fatal(tc.provider, body)
		}
		if tc.provider == "deepseek" && body["messages"].([]object)[1]["reasoning_content"] != "" {
			t.Fatal(body)
		}
	}
}
