package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
)

type AuthStatusError struct{ Code int }

func (s *AuthStatusError) Error() string { return "provider authentication not ready" }

func authCommand(ctx context.Context, args []string, in *os.File, out, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected auth login, logout, check, print-api-key or print-bearer-token")
	}
	action, args := args[0], args[1:]
	flags := flag.NewFlagSet("auth", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var dir, provider, model string
	var apiKey, structured, credentials, noRefresh, noBrowser bool
	var expiry time.Duration
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		provider, args = args[0], args[1:]
	}
	flags.StringVar(&provider, "provider", provider, "provider name")
	flags.StringVar(&model, "model", "", "provider/model")
	flags.StringVar(&dir, "agent-dir", "", "agent directory")
	flags.BoolVar(&apiKey, "api-key", false, "prompt for API key")
	flags.BoolVar(&structured, "json", false, "JSON status")
	flags.BoolVar(&credentials, "credentials", false, "include secret in auth check")
	flags.BoolVar(&noRefresh, "no-refresh", false, "disable OAuth refresh")
	flags.BoolVar(&noBrowser, "no-browser", false, "print sign-in link")
	flags.DurationVar(&expiry, "min-expiry", 0, "minimum remaining token lifetime")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 1 && provider == "" {
		provider = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return errors.New("unexpected auth argument")
	}
	if p, id, ok := strings.Cut(model, "/"); ok && (provider == "" || p == provider) {
		provider, model = p, id
	}
	if provider == "" || strings.TrimSpace(provider) != provider || expiry < 0 {
		return errors.New("specify --provider or a qualified --model")
	}
	base, err := packages.AgentDir(dir)
	if err != nil {
		return err
	}
	store := oauth.Store{Dir: base}
	if action == "logout" {
		return store.Save(ctx, provider, oauth.Credential{})
	}
	report := func(status, reason, kind, secret string) error {
		data := map[string]string{"status": status, "provider": provider}
		if reason != "" {
			data["reason"] = reason
		}
		if kind != "" {
			data["authType"] = kind
		}
		if credentials && status == "ready" {
			data["credential"] = secret
		}
		var writeErr error
		if structured || credentials {
			writeErr = json.NewEncoder(out).Encode(data)
		} else {
			_, writeErr = fmt.Fprintln(out, status)
		}
		if writeErr != nil {
			return writeErr
		}
		switch status {
		case "ready":
			return nil
		case "not_ready":
			return &AuthStatusError{1}
		default:
			return &AuthStatusError{2}
		}
	}
	reg, err := env.LoadRegistry(base)
	if err != nil {
		if action == "check" {
			return report("invalid", "invalid_state", "", "")
		}
		return err
	}
	if !reg.Has(provider) {
		if action == "check" {
			return report("not_ready", "provider_not_found", "", "")
		}
		return fmt.Errorf("unknown provider %q", provider)
	}
	switch action {
	case "login":
		if !apiKey &&
			(provider == "openai-codex" || provider == "openrouter" || provider == "kimi-coding" || provider == "github-copilot") {
			if !noBrowser && in != nil && term.IsTerminal(in.Fd()) {
				store.OpenURL = oauth.OpenBrowser
			}
			return store.Login(ctx, provider, stderr)
		}
		if in == nil || !term.IsTerminal(in.Fd()) {
			return errors.New("API key login requires a terminal")
		}
		_, _ = fmt.Fprint(stderr, "API key: ")
		value, err := term.ReadPassword(in.Fd())
		_, _ = fmt.Fprintln(stderr)
		if err != nil {
			return err
		}
		defer clear(value)
		key := strings.TrimSpace(string(value))
		if key == "" {
			return errors.New("empty API key")
		}
		return store.Save(ctx, provider, oauth.Credential{Type: "api_key", Key: key})
	case "check", "print-api-key", "print-bearer-token":
	default:
		return fmt.Errorf("unknown authentication action %q", action)
	}
	endpoint, err := reg.Resolve(provider, model, "")
	kind, secret := "api_key", endpoint.Key
	if err == nil && endpoint.Token != nil {
		kind = "oauth"
		if provider == "google-vertex" {
			secret, err = endpoint.Token(ctx)
		} else {
			secret, err = store.Token(ctx, provider, expiry, !noRefresh)
		}
	}
	if action == "check" {
		if err != nil {
			return report("invalid", "invalid_state", "", "")
		}
		if secret == "" {
			return report("not_ready", "credentials_not_configured", "", "")
		}
		return report("ready", "", kind, secret)
	}
	if err != nil {
		return err
	}
	if secret == "" || action == "print-api-key" && kind != "api_key" ||
		action == "print-bearer-token" && kind != "oauth" {
		return errors.New("requested credential type unavailable")
	}
	_, err = fmt.Fprintln(out, secret)
	return err
}
