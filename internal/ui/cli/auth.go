package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/integration/local/console"
	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
)

func authCommand(ctx context.Context, args []string, in *os.File, out, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(out, authHelp)
		return err
	}
	opts, err := parseAuthOptions(args[0], args[1:], stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if args[0] == "check" {
			_, _ = fmt.Fprintln(stderr, err)
			return &AuthStatusError{2}
		}
		return err
	}
	base, err := packages.AgentDir(opts.dir)
	if err != nil {
		return err
	}
	store := oauth.Store{Dir: base}
	if opts.action == "logout" {
		return store.Save(ctx, opts.provider, oauth.Credential{})
	}
	reg, err := config.LoadRegistry(base)
	if err == nil && opts.model != "" {
		var selected catalog.Selection
		selected, err = reg.ResolveModel(opts.provider, opts.model)
		if err == nil {
			opts.provider, opts.model = selected.Provider, selected.ID
		}
	}
	if err != nil {
		if opts.action == "check" {
			return opts.report(out, "invalid", "invalid_state", "", "")
		}
		return err
	}
	if !reg.Has(opts.provider) {
		if opts.action == "check" {
			return opts.report(out, "not_ready", "provider_not_found", "", "")
		}
		return fmt.Errorf("unknown provider %q", opts.provider)
	}
	if opts.action == "login" {
		login := console.LoginOptions{
			Provider:   opts.provider,
			APIKey:     opts.apiKey,
			ManualCode: opts.manualCode,
			NoBrowser:  opts.noBrowser,
			DeviceCode: opts.deviceCode,
		}
		return login.Login(ctx, store, in, stderr)
	}
	if opts.action == "check" {
		return opts.check(ctx, reg, store, out)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return opts.printCredential(ctx, reg, store, out)
}
