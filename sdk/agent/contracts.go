package agent

import (
	"context"
	"encoding/json"
)

// Model completes one turn and may stream text through the callback.
type Model interface {
	Complete(context.Context, []Message, []Tool, func(string)) (Message, error)
}

// Tools exposes the tool definitions sent to a model and their implementations.
type Tools interface {
	Definitions() []Tool
	Execute(context.Context, string, json.RawMessage) (string, error)
}

// ContentTools optionally returns structured blocks, including images.
type ContentTools interface {
	ExecuteContent(context.Context, string, json.RawMessage) ([]Block, error)
}

// ParallelTools opts individual read-only tools into concurrent execution.
type ParallelTools interface{ Parallel(string) bool }

// Journal persists messages in conversation order.
type Journal interface{ Append(Message) error }
