// Command pi-env serves the file and command subset of Pi's stdio execution protocol.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/gonnafaraway/pi-go/env"
)

func main() {
	if len(os.Args) != 4 || os.Args[1] != "serve" || os.Args[2] != "--token" {
		_, _ = fmt.Fprintln(os.Stderr, "usage: pi-env serve --token TOKEN")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	err := env.Serve(ctx, os.Stdin, os.Stdout, os.Args[3])
	cancel()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
