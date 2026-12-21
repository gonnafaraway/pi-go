// Package agent models provider-independent Pi conversations.
package agent

import "encoding/json"

type Cost struct {
	TotalFromProvider bool    `json:"totalFromProvider,omitempty"`
	Input             float64 `json:"input"`
	Output            float64 `json:"output"`
	CacheRead         float64 `json:"cacheRead"`
	CacheWrite        float64 `json:"cacheWrite"`
	Total             float64 `json:"total"`
}
type Usage struct {
	Reasoning    int   `json:"reasoning,omitempty"`
	CacheWrite1h int   `json:"cacheWrite1h,omitempty"`
	ImageOutput  *int  `json:"imageOutput,omitempty"`
	Cost         *Cost `json:"cost,omitempty"`
	Input        int   `json:"input"`
	Output       int   `json:"output"`
	CacheRead    int   `json:"cacheRead"`
	CacheWrite   int   `json:"cacheWrite"`
	TotalTokens  int   `json:"totalTokens"`
}

type Block struct {
	Thinking          string          `json:"thinking,omitempty"`
	ThinkingSignature string          `json:"thinkingSignature,omitempty"`
	Redacted          bool            `json:"redacted,omitempty"`
	ThoughtSignature  string          `json:"thoughtSignature,omitempty"`
	TextSignature     string          `json:"textSignature,omitempty"`
	Data              string          `json:"data,omitempty"`
	MIMEType          string          `json:"mimeType,omitempty"`
	Type              string          `json:"type"`
	Text              string          `json:"text,omitempty"`
	ID                string          `json:"id,omitempty"`
	Name              string          `json:"name,omitempty"`
	Arguments         json.RawMessage `json:"arguments,omitempty"`
}

// CustomMessage controls display of extension context. Its metadata must
// stay out of the model payload and the assistant's input history.
type CustomMessage struct {
	Kind    string
	Display bool
}

type Message struct {
	*SystemFields
	Summary               *ContextSummary `json:"-"`
	ShellSource           *Message        `json:"-"`
	Custom                *CustomMessage  `json:"-"`
	ErrorMessage          string          `json:"errorMessage,omitempty"`
	RawStopReason         string          `json:"rawStopReason,omitempty"`
	ResponseID            string          `json:"responseId,omitempty"`
	ResponseModel         string          `json:"responseModel,omitempty"`
	ThinkingLevel         string          `json:"thinkingLevel,omitempty"`
	ProviderThinkingLevel string          `json:"providerThinkingLevel,omitempty"`
	*ShellResult
	Command            string  `json:"command,omitempty"`
	ExcludeFromContext bool    `json:"excludeFromContext,omitempty"`
	Usage              *Usage  `json:"usage,omitempty"`
	API                string  `json:"api,omitempty"`
	Role               string  `json:"role"`
	Content            []Block `json:"content"`
	ToolCallID         string  `json:"toolCallId,omitempty"`
	ToolName           string  `json:"toolName,omitempty"`
	IsError            bool    `json:"isError,omitempty"`
	Timestamp          int64   `json:"timestamp"`
	Model              string  `json:"model,omitempty"`
	Provider           string  `json:"provider,omitempty"`
	StopReason         string  `json:"stopReason,omitempty"`
}

type Tool struct {
	PromptSnippet       string          `json:"-"`
	PromptGuidelines    []string        `json:"-"`
	ConstrainedSampling json.RawMessage `json:"constrainedSampling,omitempty"`
	Name                string          `json:"name"`
	Description         string          `json:"description"`
	Parameters          map[string]any  `json:"parameters"`
}

// UnmarshalJSON reads local registration metadata. Only the provider-facing
// schema is serialized into API requests and the session journal.
func (t *Tool) UnmarshalJSON(data []byte) error {
	type plain Tool
	var v struct {
		plain
		PromptSnippet    string   `json:"promptSnippet"`
		PromptGuidelines []string `json:"promptGuidelines"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*t = Tool(v.plain)
	t.PromptSnippet = v.PromptSnippet
	t.PromptGuidelines = v.PromptGuidelines
	return nil
}

type Update struct {
	Content      string   `json:"content,omitempty"`
	ToolCall     *Block   `json:"toolCall,omitempty"`
	Partial      *Message `json:"partial,omitempty"`
	Type         string   `json:"type"`
	Delta        string   `json:"delta,omitempty"`
	ContentIndex int      `json:"contentIndex"`
}

type Event struct {
	Compaction            *Compaction     `json:"-"`
	Aborted               bool            `json:"-"`
	PartialResult         *ToolUpdate     `json:"partialResult,omitempty"`
	Attempt               int             `json:"attempt,omitempty"`
	MaxAttempts           int             `json:"maxAttempts,omitempty"`
	DelayMS               int64           `json:"delayMs,omitempty"`
	Success               *bool           `json:"success,omitempty"`
	FinalError            string          `json:"finalError,omitempty"`
	Reason                string          `json:"reason,omitempty"`
	WillRetry             bool            `json:"willRetry,omitempty"`
	ErrorMessage          string          `json:"errorMessage,omitempty"`
	ToolResults           []Message       `json:"toolResults,omitempty"`
	AssistantMessageEvent *Update         `json:"assistantMessageEvent,omitempty"`
	Type                  string          `json:"type"`
	Message               *Message        `json:"message,omitempty"`
	Messages              []Message       `json:"messages,omitempty"`
	Delta                 string          `json:"delta,omitempty"`
	ToolCallID            string          `json:"toolCallId,omitempty"`
	ToolName              string          `json:"toolName,omitempty"`
	Args                  json.RawMessage `json:"args,omitempty"`
	Result                *Message        `json:"result,omitempty"`
	IsError               bool            `json:"isError,omitempty"`
}

// UnmarshalJSON accepts both string user messages and typed Pi content blocks.
func (m *Message) UnmarshalJSON(data []byte) error {
	type plain Message
	var wire struct {
		*plain
		Content json.RawMessage `json:"content"`
	}
	*m = Message{}
	wire.plain = (*plain)(m)
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if len(wire.Content) == 0 {
		return nil
	}
	if wire.Content[0] == '"' {
		var value string
		if err := json.Unmarshal(wire.Content, &value); err != nil {
			return err
		}
		m.Content = Text(value)
		return nil
	}
	return json.Unmarshal(wire.Content, &m.Content)
}

func Text(value string) []Block { return []Block{{Type: "text", Text: value}} }
