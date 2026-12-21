package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
)

type updates struct {
	dir       string
	source    string
	target    string
	local     bool
	offline   bool
	force     bool
	withTools bool
}

func parseUpdates(args []string) (updates, error) {
	o := updates{offline: os.Getenv("PI_OFFLINE") == "1"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--agent-dir":
			i++
			if i == len(args) {
				return o, errors.New("missing agent directory")
			}
			o.dir = args[i]
		case "--offline":
			o.offline = true
		case "--local", "-l":
			o.local = true
		case "--with-tools":
			// Accepted for older scripts. All tools now ship in pi.
			o.withTools = true
		case "--force":
			o.force = true
		default:
			if o.target != "" {
				return o, errors.New("choose only one update target")
			}
			switch arg {
			case "--self", "self", "pi":
				o.target = "self"
			case "--models", "--all", "--extensions", "--release":
				o.target = strings.TrimPrefix(arg, "--")
			default:
				if arg == "--extension" {
					i++
					if i == len(args) {
						return o, errors.New("missing extension source")
					}
					arg = args[i]
				}
				if arg == "" || strings.HasPrefix(arg, "-") {
					return o, fmt.Errorf("invalid update target %q", arg)
				}
				o.target = "extensions"
				o.source = arg
			}
		}
	}
	if o.target == "" {
		o.target = "self"
	}
	if o.withTools && o.target != "release" {
		return o, errors.New("--with-tools requires --release")
	}
	if o.local && o.target != "extensions" {
		return o, errors.New("--local requires an extension update")
	}
	if o.force && o.target != "self" && o.target != "all" && o.target != "release" {
		return o, errors.New("--force requires --self, --release or --all")
	}
	if o.offline && o.target != "extensions" {
		return o, errors.New("updating pi or model catalogs requires network access")
	}
	return o, nil
}

func updateCommand(ctx context.Context, args []string, out, stderr io.Writer) error {
	o, err := parseUpdates(args)
	if err != nil {
		return err
	}
	if o.target == "release" {
		return packages.UpdateRelease(ctx, o.force, out, stderr)
	}
	dir, err := packages.AgentDir(o.dir)
	if err != nil {
		return err
	}
	switch o.target {
	case "models":
		registry, err := config.LoadRegistry(dir)
		if err != nil {
			return err
		}
		if err = registry.RefreshModelsNow(ctx); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Model catalogs refreshed")
		return err
	case "self", "all":
		if err = packages.UpdateSelf(ctx, dir, o.force, out, stderr); err != nil || o.target == "self" {
			return err
		}
	}
	cmd := []string{"update", "--agent-dir", dir}
	if o.local {
		cmd = append(cmd, "--local")
	}
	if o.offline {
		cmd = append(cmd, "--offline")
	}
	if o.source == "" {
		cmd = append(cmd, "--extensions")
	} else {
		cmd = append(cmd, o.source)
	}
	_, err = packages.Command(ctx, cmd, out)
	return err
}
