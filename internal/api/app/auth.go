package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
	"github.com/gonnafaraway/pi-go/internal/api/repository/preferences"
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
	reg, err := env.LoadRegistry(base)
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
		return opts.login(ctx, store, in, stderr)
	}
	if opts.action == "check" {
		return opts.check(ctx, reg, store, out)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return opts.printCredential(ctx, reg, store, out)
}

func (o authOptions) login(ctx context.Context, store oauth.Store, in *os.File, stderr io.Writer) error {
	terminal := in != nil && term.IsTerminal(in.Fd())
	if !o.apiKey && oauth.SupportsLogin(o.provider) {
		store.DeviceCode = o.deviceCode
		if o.manualCode {
			if !terminal {
				return errors.New("manual login requires a terminal")
			}
			store.ManualCode = func() (string, error) {
				return readSecret(in, stderr, "Sign-in code or redirect URL")
			}
		}
		if !o.noBrowser && terminal {
			store.OpenURL = oauth.OpenBrowser
		}
		if o.provider == "openai" {
			id, err := preferences.DeviceID(ctx, store.Dir)
			if err != nil {
				return err
			}
			store.DeviceID = id
		}
		return store.Login(ctx, o.provider, stderr)
	}
	if !terminal {
		return errors.New("API key login requires a terminal")
	}
	key, err := readSecret(in, stderr, "API key")
	if err != nil {
		return err
	}
	return store.Save(ctx, o.provider, oauth.Credential{Type: "api_key", Key: key})
}

func readSecret(in *os.File, stderr io.Writer, prompt string) (string, error) {
	_, _ = fmt.Fprint(stderr, prompt+": ")
	value, err := term.ReadPassword(in.Fd())
	_, _ = fmt.Fprintln(stderr)
	if err != nil {
		return "", err
	}
	defer clear(value)
	key := strings.TrimSpace(string(value))
	if key == "" {
		return "", errors.New("empty " + prompt)
	}
	return key, nil
}
