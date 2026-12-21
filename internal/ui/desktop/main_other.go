//go:build !windows

// Package desktop starts the native Pi window where supported.
package desktop

import (
	"context"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/integration/local/roam"
)

func launch(context.Context, roam.Client) error {
	return errors.New("--desktop requires Windows and the WebView2 Runtime")
}
