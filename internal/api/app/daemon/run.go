// Package daemon serves the file and command subset of Pi's stdio execution protocol.
package daemon

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/gonnafaraway/pi-go/internal/api/transport/env"
)

func Run(args []string) int {
	if len(args) == 3 && args[0] == "hold" {
		if err := env.HoldTerminal(args[1], args[2], os.Stdin, os.Stdout); err != nil {
			return 1
		}
		return 0
	}
	if len(args) != 3 || args[0] != "serve" || args[1] != "--token" {
		_, _ = fmt.Fprintln(os.Stderr, "usage: pi-env serve --token TOKEN")
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	err := env.ServeDaemon(ctx, os.Stdin, os.Stdout, args[2])
	cancel()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
