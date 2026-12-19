// Package agent models provider-independent Pi conversations.
package agent

import "encoding/json"

type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total,omitempty"`
}
type Usage struct {
	Cost        *Cost `json:"cost,omitempty"`
	Input       int   `json:"input"`
	Output      int   `json:"output"`
	CacheRead   int   `json:"cacheRead"`
	CacheWrite  int   `json:"cacheWrite"`
	TotalTokens int   `json:"totalTokens"`
}

type Block struct {
	ThoughtSignature string          `json:"thoughtSignature,omitempty"`
	TextSignature    string          `json:"textSignature,omitempty"`
	Data             string          `json:"data,omitempty"`
	MIMEType         string          `json:"mimeType,omitempty"`
	Type             string          `json:"type"`
	Text             string          `json:"text,omitempty"`
	ID               string          `json:"id,omitempty"`
	Name             string          `json:"name,omitempty"`
	Arguments        json.RawMessage `json:"arguments,omitempty"`
}

type Message struct {
	Usage      *Usage  `json:"usage,omitempty"`
	API        string  `json:"api,omitempty"`
	Role       string  `json:"role"`
	Content    []Block `json:"content"`
	ToolCallID string  `json:"toolCallId,omitempty"`
	ToolName   string  `json:"toolName,omitempty"`
	IsError    bool    `json:"isError,omitempty"`
	Timestamp  int64   `json:"timestamp"`
	Model      string  `json:"model,omitempty"`
	Provider   string  `json:"provider,omitempty"`
	StopReason string  `json:"stopReason,omitempty"`
}

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type Update struct {
	Type         string `json:"type"`
	Delta        string `json:"delta"`
	ContentIndex int    `json:"contentIndex"`
}

type Event struct {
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

func Text(value string) []Block { return []Block{{Type: "text", Text: value}} }
