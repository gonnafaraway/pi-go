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

	"github.com/gonnafaraway/pi-go/evals"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(os.Stderr, "pi-evals:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	var options evals.DockerOptions
	var pattern string
	flags := flag.NewFlagSet("pi-evals", flag.ContinueOnError)
	flags.StringVar(&options.Repository, "repo", "", "trusted Pi repository with packages/evals/docker/Dockerfile")
	flags.StringVar(&options.Artifacts, "artifacts", "", "new output directory")
	flags.StringVar(&options.AuthFile, "auth", "", "evaluation auth.json outside the repository")
	flags.StringVar(&options.Model, "model", "", "model ID")
	flags.StringVar(&options.Provider, "provider", "", "provider name")
	flags.IntVar(&options.Repeats, "runs-per-variant", 1, "number of paired runs per case")
	flags.StringVar(&pattern, "testNamePattern", "", "Vitest name filter")
	flags.StringVar(&pattern, "t", "", "Vitest name filter")
	if err := flags.Parse(args); err != nil {
		return err
	}
	options.Log = os.Stderr
	d, err := evals.BuildDocker(ctx, options)
	if err != nil {
		return err
	}
	report, err := d.Evaluate(ctx, flags.Args(), pattern)
	if report.ProtocolDigest != "" {
		_, _ = fmt.Fprintf(os.Stdout, "\n%s\n\nArtifacts: %s\n", report.Text(), options.Artifacts)
		if len(report.BlockedPairs) > 0 {
			err = errors.Join(err, fmt.Errorf("%d blocked evaluation pairs", len(report.BlockedPairs)))
		}
	}
	return err
}
