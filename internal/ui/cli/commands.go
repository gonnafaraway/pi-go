package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
	"github.com/gonnafaraway/pi-go/internal/version"
)

func Dispatch(ctx context.Context, argv []string, in *os.File, out, stderr io.Writer) ([]string, bool, error) {
	argv, err := agentDirArgs(argv)
	if err != nil {
		return nil, true, err
	}
	if len(argv) > 0 {
		switch argv[0] {
		case "mcp":
			return nil, true, mcpCommand(ctx, argv[1:], in, out)
		case "auth":
			return nil, true, authCommand(ctx, argv[1:], in, out, stderr)
		case "update":
			return nil, true, updateCommand(ctx, argv[1:], out, stderr)
		}
	}
	if handled, err := packages.Command(ctx, argv, out); handled {
		return nil, true, err
	}

	return argv, false, nil
}

func Inspect(ctx context.Context, o config.Options, out, stderr io.Writer, startup *coding.Startup) (bool, error) {
	switch {
	case o.Export != "":
		return true, exportSession(o.Export, o.Output, out)
	case o.Version:
		_, err := fmt.Fprintln(out, "pi-go", version.Current())
		return true, err
	case o.List:
		return true, listModels(ctx, o, out, stderr, startup)
	case o.Model == "":
		return true, errors.New("specify --model")
	}
	return false, nil
}

func exportSession(source, output string, out io.Writer) error {
	log, err := session.Load(source)
	if err != nil {
		return err
	}
	path, err := log.ExportBranch(output)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, path)
	return err
}
