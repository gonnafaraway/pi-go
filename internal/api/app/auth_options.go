package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const authHelp = `Usage:
  pi auth login <provider> [--api-key | --manual-code | --device-code] [--no-browser]
  pi auth logout <provider>
  pi auth check [--provider NAME] [--model ID] [--json] [--credentials] [--no-refresh]
  pi auth print-api-key [--provider NAME] [--model ID]
  pi auth print-bearer-token [--provider NAME] [--model ID] [--min-expiry 30m]

Checks return 0 for ready, 1 for not_ready and 2 for invalid.
Only request --credentials when the output is safe for secrets.
`

type authOptions struct {
	action, provider, model, dir                                      string
	apiKey, manualCode, noBrowser, structured, credentials, noRefresh bool
	deviceCode                                                        bool
	expiry                                                            time.Duration
}

var expiryPattern = regexp.MustCompile(`^[0-9]+(ms|s|m|h)$`)

func parseAuthOptions(action string, args []string, stderr io.Writer) (authOptions, error) {
	o := authOptions{action: action}
	flags := flag.NewFlagSet("auth "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.provider, "provider", "", "provider name")
	flags.StringVar(&o.dir, "agent-dir", "", "agent directory")
	if action != "login" && action != "logout" {
		flags.StringVar(&o.model, "model", "", "model ID or provider/model")
	}
	switch action {
	case "login":
		flags.BoolVar(&o.deviceCode, "device-code", false, "use Radius device authorization")
		flags.BoolVar(&o.manualCode, "manual-code", false, "paste a sign-in code or redirect URL")
		flags.BoolVar(&o.apiKey, "api-key", false, "prompt for API key")
		flags.BoolVar(&o.noBrowser, "no-browser", false, "print sign-in link")
	case "check":
		flags.BoolVar(&o.structured, "json", false, "JSON status")
		flags.BoolVar(&o.credentials, "credentials", false, "include credential in output")
		flags.BoolVar(&o.noRefresh, "no-refresh", false, "read existing credentials without refreshing")
	case "print-bearer-token":
		o.expiry = 30 * time.Minute
		flags.Func("min-expiry", "minimum remaining token lifetime", func(s string) error {
			if !expiryPattern.MatchString(s) {
				return errors.New("expected a duration such as 30m or 1h")
			}
			d, err := time.ParseDuration(s)
			o.expiry = d
			return err
		})
	case "logout", "print-api-key":
	default:
		return o, fmt.Errorf("unknown authentication action %q", action)
	}
	var positional string
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			return o, err
		}
		if flags.NArg() == 0 {
			break
		}
		if positional != "" || strings.HasPrefix(flags.Arg(0), "-") {
			return o, errors.New("unexpected auth argument")
		}
		positional = flags.Arg(0)
		args = flags.Args()[1:]
	}
	if positional != "" {
		if o.provider != "" {
			return o, errors.New("provider specified twice")
		}
		o.provider = positional
	}
	o.provider = strings.TrimSpace(o.provider)
	o.model = strings.TrimSpace(o.model)
	if o.provider == "" && o.model == "" {
		return o, errors.New("specify --provider or --model")
	}
	if o.deviceCode && (o.provider != "radius" || o.apiKey || o.manualCode) {
		return o, errors.New("--device-code requires Radius login without --api-key or --manual-code")
	}
	if o.manualCode &&
		(o.apiKey || o.provider != "openai" && o.provider != "anthropic" && o.provider != "openrouter" && o.provider != "google-ai-ultra" && o.provider != "radius") {
		return o, errors.New(
			"--manual-code requires OpenAI, Anthropic, OpenRouter, Radius or Google AI Ultra login without --api-key",
		)
	}
	return o, nil
}
