package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/gonnafaraway/pi-go/internal/api/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := app.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "pi:", err)
		os.Exit(1)
	}
}
