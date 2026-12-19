package agent

import "context"

// ShellContext is a snapshot for a tool batch. It carries no credentials.
type (
	ShellContext    struct{ ID, File, Provider, Model, Thinking string }
	shellContextKey struct{}
)

func WithShellContext(ctx context.Context, meta ShellContext) context.Context {
	return context.WithValue(ctx, shellContextKey{}, meta)
}

func ShellContextFrom(ctx context.Context) ShellContext {
	meta, _ := ctx.Value(shellContextKey{}).(ShellContext)
	return meta
}
