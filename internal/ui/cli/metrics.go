package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/local/memory"
	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

func Metrics(args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("metrics", flag.ContinueOnError)
	flags.SetOutput(stderr)
	k := flags.Int("k", 2, "number of successful repetitions")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: pi metrics [--k 2] FILE")
	}
	f, err := os.Open(flags.Arg(0))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	summary, err := metrics.Summarize(f, *k)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(summary)
}

func (o Input) task(
	ctx context.Context,
	emit func(agent.Event),
	run func(context.Context, func(agent.Event)) error,
) (err error) {
	var verified *bool
	if o.MetricsFile != "" {
		f, e := os.OpenFile(o.MetricsFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if e != nil {
			return e
		}
		var expected []string
		for _, name := range strings.Split(o.ExpectedTools, ",") {
			if name = strings.TrimSpace(name); name != "" {
				expected = append(expected, name)
			}
		}
		var task *metrics.Task
		ctx, task = metrics.Start(ctx, o.TaskID, expected)
		send := emit
		emit = func(e agent.Event) { task.Observe(e); send(e) }
		defer func() {
			r := task.Finish(err == nil, verified, memory.Peak())
			err = errors.Join(err, json.NewEncoder(f).Encode(r), f.Close())
		}()
	}
	if o.VerifyCommand != "" {
		verified = new(false)
	}
	if err = run(ctx, emit); err != nil {
		return err
	}
	if verified == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if o.Shell == nil {
		return errors.New("verification requires an enabled shell")
	}
	result, err := o.Shell(ctx, o.VerifyCommand)
	if err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	if result.Cancelled || result.ExitCode == nil {
		return errors.New("verification did not finish")
	}
	if *result.ExitCode != 0 {
		return fmt.Errorf("verification failed with exit %d: %s", *result.ExitCode, result.Output)
	}
	*verified = true
	return nil
}
