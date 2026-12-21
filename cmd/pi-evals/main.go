// Command pi-evals compares the two documentation variants of a trusted Pi
// checkout. Running it with real credentials may incur provider charges.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/gonnafaraway/pi-go/internal/api/app/evaluation"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := evaluation.Run(ctx, os.Args[1:])
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(os.Stderr, "pi-evals:", err)
		os.Exit(1)
	}
}
