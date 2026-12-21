// Package app composes the dependencies for a single Pi invocation.
package app

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/gonnafaraway/pi-go/internal/handlers/rpc"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
	"github.com/gonnafaraway/pi-go/internal/service/inference"
	"github.com/gonnafaraway/pi-go/internal/ui/cli"
	"github.com/gonnafaraway/pi-go/internal/ui/desktop"
	"github.com/gonnafaraway/pi-go/internal/ui/evaluation"
	"github.com/gonnafaraway/pi-go/internal/ui/tui"
)

func Run(ctx context.Context, argv []string, in *os.File, out, stderr io.Writer) error {
	factory := coding.Factory{NewClient: inference.NewClient, OpenLog: session.OpenSelected}
	if len(argv) > 0 {
		switch argv[0] {
		case "--desktop":
			return desktop.Launch(ctx, argv[1:], out, factory)
		case "metrics":
			return cli.Metrics(argv[1:], out, stderr)
		case "evals":
			return evaluation.Run(ctx, argv[1:], out, stderr)
		case "env":
			return cli.Environment(ctx, argv[1:], in, out)
		case "serve", "hold":
			// The Pi execution protocol launches a trusted executable without a subcommand.
			if len(argv) == 3 &&
				(argv[0] == "hold" && filepath.IsAbs(argv[1]) || argv[0] == "serve" && argv[1] == "--token") {
				return cli.Environment(ctx, argv, in, out)
			}
		}
	}
	argv, handled, err := cli.Dispatch(ctx, argv, in, out, stderr)
	if handled || err != nil {
		return err
	}

	startup := coding.NewStartup()
	o, err := startup.Parse(ctx, argv, stderr, tui.TrustPrompt(in, out, stderr), tui.StartupUI(in, out))
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if handled, err := cli.Inspect(ctx, o, out, stderr, startup); handled || err != nil {
		return err
	}

	fullscreen := o.TUI == "fullscreen" && o.Mode == "text" && !o.Print && tui.Interactive(in, out)
	active, err := factory.Open(ctx, startup, o, stderr, fullscreen, nil, nil)
	if err != nil {
		return err
	}
	defer active.Close()
	o = active.Options
	if o.Mode == "rpc" {
		state := rpc.NewState(active.Runtime, active.Conversation, active.Log, active.Client)
		return rpc.Serve(ctx, in, out, active.Chat, state)
	}
	if fullscreen {
		return tui.Run(ctx, o, in, out, active.Chat, active.Log, active.Models, active.Local.Shell, active.Runtime)
	}
	input := cli.Input{
		MetricsFile:   o.MetricsFile,
		TaskID:        o.TaskID,
		ExpectedTools: o.ExpectedTools,
		VerifyCommand: o.VerifyCommand,
		Shell:         active.Local.Shell,
		Mode:          o.Mode,
		Prompt:        o.Prompt,
		Print:         o.Print,
		Provider:      o.Provider,
		Model:         o.Model,
		Images:        o.Images,
		AgentDir:      o.AgentDir,
	}
	return cli.Run(ctx, input, in, out, stderr, active.Chat, active.Log.Path)
}
