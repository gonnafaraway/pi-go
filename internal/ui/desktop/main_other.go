//go:build !windows

// Package desktop starts the native Pi window where supported.
package desktop

import (
	"context"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/integration/local/roam"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
)

func launch(context.Context, roam.Client, coding.Factory) error {
	return errors.New("--desktop requires Windows and the WebView2 Runtime")
}
