package desktop

import (
	"context"
	"fmt"
	"io"

	"github.com/gonnafaraway/pi-go/internal/integration/local/roam"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
)

// Launch validates the profile before initializing the native window.
func Launch(ctx context.Context, args []string, out io.Writer, factory coding.Factory) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, "Usage: pi --desktop [--pi NAME | --dir PATH] [--legacy-p4] (Windows, WebView2)")
		return err
	}
	client, err := roam.WindowProfile(args)
	if err != nil {
		return err
	}
	return launch(ctx, client, factory)
}
