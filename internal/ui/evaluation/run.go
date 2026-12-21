// Package evaluation compares the two documentation variants of a trusted Pi
// checkout. Running it with real credentials may incur provider charges.
package evaluation

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/gonnafaraway/pi-go/internal/integration/local/docker"
)

func Run(ctx context.Context, args []string, out, stderr io.Writer) error {
	var options docker.DockerOptions
	var pattern string
	flags := flag.NewFlagSet("pi evals", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&options.Repository, "repo", "", "trusted Pi repository with packages/evals/docker/Dockerfile")
	flags.StringVar(&options.Artifacts, "artifacts", "", "new output directory")
	flags.StringVar(&options.AuthFile, "auth", "", "evaluation auth.json outside the repository")
	flags.StringVar(&options.Model, "model", "", "model ID")
	flags.StringVar(&options.Provider, "provider", "", "provider name")
	flags.IntVar(&options.Repeats, "runs-per-variant", 1, "number of paired runs per case")
	flags.StringVar(&pattern, "testNamePattern", "", "Vitest name filter")
	flags.StringVar(&pattern, "t", "", "Vitest name filter")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	options.Log = stderr
	d, err := docker.BuildDocker(ctx, options)
	if err != nil {
		return err
	}
	report, err := d.Evaluate(ctx, flags.Args(), pattern)
	if report.ProtocolDigest != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n\nArtifacts: %s\n", report.Text(), options.Artifacts)
		if len(report.BlockedPairs) > 0 {
			err = errors.Join(err, fmt.Errorf("%d blocked evaluation pairs", len(report.BlockedPairs)))
		}
	}
	return err
}
