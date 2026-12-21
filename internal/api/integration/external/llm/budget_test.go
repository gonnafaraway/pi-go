package llm

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
)

func TestBudgetAgainstPi(t *testing.T) {
	if os.Getenv("PI_TEST_PI_NPM") == "" {
		t.Skip("set PI_TEST_PI_NPM to the pinned Pi installation")
	}
	cases := []struct {
		id            string
		window, limit int
		history       []agent.Message
		overrides     catalog.ThinkingBudgets
	}{
		{"gemini-2.5-flash", 32768, 32768, []agent.Message{}, nil},
		{
			"gemini-2.5-flash-lite",
			8192,
			8192,
			[]agent.Message{
				{
					Role:      "user",
					Timestamp: 1,
					Content: []agent.Block{
						{Type: "text", Text: "Привет 🌎"},
						{Type: "image", Data: "AA==", MIMEType: "image/png"},
					},
				},
			},
			catalog.ThinkingBudgets{"low": 1111},
		},
		{"gemini-2.5-pro", 200000, 65536, usageAt(140000, 1), catalog.ThinkingBudgets{"high": 50000}},
		{"gemini-2.5-pro", 200000, 65536, usageAt(161127, 1), nil},
		{"gemini-2.5-pro", 8192, 8192, usageAt(4200, 1), nil},
		{"gemini-2.5-flash-lite", 65536, 8192, usageAt(55000, 10), catalog.ThinkingBudgets{"high": 5555}},
		{
			"gemini-2.5-pro",
			65536,
			65536,
			[]agent.Message{
				{
					Role:      "system",
					Timestamp: 10,
					Content:   []agent.Block{{Type: "text", Text: "intro"}},
					SystemFields: &agent.SystemFields{
						Sections: json.RawMessage(`{"guidance":"use tests","a":null}`),
						ToolsAdded: []json.RawMessage{
							json.RawMessage(`{"name":"read"}`),
						},
						ToolsRemoved: []json.RawMessage{json.RawMessage(`"edit"`)},
					},
				},
				{
					Role:       "assistant",
					Timestamp:  20,
					StopReason: "error",
					Usage:      &agent.Usage{Input: 8192},
					Content: []agent.Block{
						{
							Type:     "thinking",
							Thinking: "plan",
						},
						{Type: "toolCall", Name: "go", Arguments: json.RawMessage(`{"q":"👋"}`)},
					},
				},
				{Role: "toolResult", Timestamp: 30, Content: []agent.Block{{Type: "text", Text: "ok"}}},
			},
			catalog.ThinkingBudgets{"minimal": 64, "medium": 1234},
		},
	}
	var rows []object
	for _, c := range cases {
		meta := catalog.Model{Reasoning: true, ID: c.id, MaxTokens: c.limit, ContextWindow: c.window}
		for _, level := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
			input := agent.ProviderTokens(c.history, "", nil)
			limit := meta.OutputLimit(input)
			cfg := googleThinking(meta, c.id, level, c.overrides)
			rows = append(rows, object{
				"model":    meta,
				"messages": c.history,
				"level":    level,
				"budgets":  c.overrides,
				"got": object{
					"input":  input,
					"output": limit,
					"budget": c.overrides.Budget(level, limit),
					"google": cfg["thinkingBudget"],
				},
			})
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "thinking-budgets.mjs")
	cmd := exec.CommandContext(t.Context(), "node", script)
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	t.Log(string(out))
}

func usageAt(tokens int, timestamp int64) []agent.Message {
	return []agent.Message{
		{Role: "user", Timestamp: timestamp, Content: []agent.Block{{Type: "text", Text: "Question"}}},
		{
			Role:       "assistant",
			Timestamp:  2,
			StopReason: "stop",
			Usage:      &agent.Usage{TotalTokens: tokens},
			Content:    []agent.Block{{Type: "text", Text: "Answer"}},
		},
		{Role: "user", Timestamp: 20, Content: []agent.Block{{Type: "text", Text: "Next"}}},
	}
}

func TestThinkingBudgetPayloads(t *testing.T) {
	history := usageAt(9998, 1)
	// 20000 - 9998 reported - 2 trailing - 4096 safety = 5904.
	meta := catalog.Model{ID: "custom-claude", Reasoning: true, MaxTokens: 32768, ContextWindow: 20000}
	client := Client{
		BaseURL:         "https://example.test",
		Model:           meta.ID,
		Thinking:        "xhigh",
		ThinkingBudgets: catalog.ThinkingBudgets{"high": 12000},
	}
	payload := func(api string) object {
		t.Helper()
		client.API = api
		_, raw, err := client.payload(history, nil, meta)
		if err != nil {
			t.Fatal(err)
		}
		var body object
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	body := payload("anthropic-messages")
	if body["max_tokens"] != 5904.0 || body["thinking"].(object)["budget_tokens"] != 4880.0 {
		t.Fatal(body)
	}
	body = payload(bedrock.API)
	if body["inferenceConfig"].(object)["maxTokens"] != 5904.0 ||
		body["additionalModelRequestFields"].(object)["thinking"].(object)["budget_tokens"] != 4880.0 {
		t.Fatal(body)
	}
	for _, field := range []string{"thinking_budget", "thinking_budget_tokens", "thinking_token_budget"} {
		meta.Compat = &catalog.Compatibility{ThinkingTokenBudgetField: field, MaxTokensField: "max_tokens"}
		body = payload("openai-completions")
		if body["max_tokens"] != 5904.0 || body[field] != 4880.0 {
			t.Fatal(body)
		}
	}
	meta.Compat = &catalog.Compatibility{SupportsThinkingTokenBudget: true}
	client.ThinkingBudgets["high"] = 2033
	body = payload("openai-completions")
	if body["max_completion_tokens"] != 5904.0 || body["thinking_token_budget"] != 2033.0 {
		t.Fatal(body)
	}
	meta.Compat.ThinkingTokenBudgetField = "messages"
	body = payload("openai-completions")
	if _, ok := body["messages"].([]any); !ok {
		t.Fatal("untrusted budget field overwrote messages")
	}
	meta.Compat.ThinkingTokenBudgetField = "thinking_budget"
	client.Thinking = "off"
	if body = payload("openai-completions"); body["thinking_budget"] != nil {
		t.Fatal(body)
	}
}

func TestGoogleBudgetSelection(t *testing.T) {
	meta := catalog.Model{ID: "gemini-3-pro", Reasoning: true, Compat: &catalog.Compatibility{ThinkingConfig: "budget"}}
	budgets := catalog.ThinkingBudgets{"medium": 123}
	if got := googleThinking(meta, meta.ID, "medium", budgets); got["thinkingBudget"] != 123 {
		t.Fatal(got)
	}
	meta.Compat.ThinkingConfig = "level"
	if got := googleThinking(
		meta,
		meta.ID,
		"medium",
		budgets,
	); got["thinkingLevel"] != "MEDIUM" ||
		got["thinkingBudget"] != nil {
		t.Fatal(got)
	}
}
