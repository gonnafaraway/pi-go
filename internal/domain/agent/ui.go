package agent

import "context"

// ExtensionUI carries JSON-compatible arguments and returns a string, a
// confirmation boolean or nil when the caller dismissed the dialog.
type ExtensionUI func(ctx context.Context, method string, fields map[string]any) any

type uiKey struct{}

func WithExtensionUI(ctx context.Context, ui ExtensionUI) context.Context {
	return context.WithValue(ctx, uiKey{}, ui)
}

func CurrentUI(ctx context.Context) ExtensionUI {
	ui, _ := ctx.Value(uiKey{}).(ExtensionUI)
	return ui
}
