package cli

import (
	"context"
	"errors"
	"io"

	"github.com/gonnafaraway/pi-go/internal/handlers/execution"
)

const envUsage = "usage: pi env serve --token TOKEN"

// Environment accepts the same serve/hold arguments as the upstream stdio client.
func Environment(ctx context.Context, args []string, in io.ReadCloser, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := io.WriteString(out, envUsage+"\n")
		return err
	}
	if len(args) == 3 && args[0] == "hold" {
		pipe, ok := out.(io.WriteCloser)
		if !ok {
			return errors.New("terminal holder requires an output pipe")
		}
		return execution.HoldTerminal(args[1], args[2], in, pipe)
	}
	if len(args) != 3 || args[0] != "serve" || args[1] != "--token" || args[2] == "" {
		return errors.New(envUsage)
	}
	return execution.ServeDaemon(ctx, in, out, args[2])
}
