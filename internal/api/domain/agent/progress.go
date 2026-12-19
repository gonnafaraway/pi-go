package agent

import "context"

// ToolUpdate is an in-flight tool result. It never becomes a conversation message.
type ToolUpdate struct {
	Content []Block        `json:"content"`
	Details map[string]any `json:"details,omitempty"`
}

type progressKey struct{}

func WithProgress(ctx context.Context, send func(ToolUpdate)) context.Context {
	return context.WithValue(ctx, progressKey{}, send)
}

func ReportProgress(ctx context.Context, text string, details map[string]any) {
	ReportToolUpdate(ctx, ToolUpdate{Content: Text(text), Details: details})
}

func ReportToolUpdate(ctx context.Context, update ToolUpdate) {
	send, _ := ctx.Value(progressKey{}).(func(ToolUpdate))
	if send != nil && ctx.Err() == nil {
		send(update)
	}
}
