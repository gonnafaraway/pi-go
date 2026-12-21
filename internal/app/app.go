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
	"github.com/gonnafaraway/pi-go/internal/service/coding"
	"github.com/gonnafaraway/pi-go/internal/ui/cli"
	"github.com/gonnafaraway/pi-go/internal/ui/desktop"
	"github.com/gonnafaraway/pi-go/internal/ui/evaluation"
	"github.com/gonnafaraway/pi-go/internal/ui/tui"
)

func Run(ctx context.Context, argv []string, in *os.File, out, stderr io.Writer) error {
	if len(argv) > 0 {
		switch argv[0] {
		case "--desktop":
			return desktop.Launch(ctx, argv[1:], out)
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
	runtime, err := startup.Prepare(ctx, o, stderr, fullscreen)
	if err != nil {
		return err
	}
	defer runtime.Close()
	stop := runtime.StartBackground()
	defer stop()

	o = runtime.Options()
	client := coding.NewClient(o)
	defer client.Socket.Close()
	log, err := coding.OpenLog(ctx, o, fullscreen)
	if err != nil {
		return err
	}
	session, err := runtime.NewConversation(client, log)
	if err != nil {
		return err
	}
	o = session.Options
	if o.Mode == "rpc" {
		return rpc.Serve(ctx, in, out, session.Chat, rpc.NewState(runtime, session, log, client))
	}
	if fullscreen {
		return tui.Run(ctx, o, in, out, session.Chat, log, session.Models, session.Local.Shell, runtime)
	}
	return cli.Run(ctx, o, in, out, stderr, session.Chat, log.Path)
}
