package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/gonnafaraway/pi-go/internal/app"
	"github.com/gonnafaraway/pi-go/internal/ui/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := app.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		var status *cli.AuthStatusError
		if errors.As(err, &status) {
			os.Exit(status.Code)
		}
		_, _ = fmt.Fprintln(os.Stderr, "pi:", err)
		os.Exit(1)
	}
}
