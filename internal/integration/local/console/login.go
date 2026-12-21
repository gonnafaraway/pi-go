package console

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/gonnafaraway/pi-go/internal/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/repository/preferences"
)

type LoginOptions struct {
	Provider                                  string
	APIKey, ManualCode, DeviceCode, NoBrowser bool
}

func (o LoginOptions) Login(ctx context.Context, store oauth.Store, in *os.File, stderr io.Writer) error {
	terminal := in != nil && term.IsTerminal(in.Fd())
	if !o.APIKey && oauth.SupportsLogin(o.Provider) {
		store.DeviceCode = o.DeviceCode
		if o.ManualCode {
			if !terminal {
				return errors.New("manual login requires a terminal")
			}
			store.ManualCode = func() (string, error) {
				return readSecret(in, stderr, "Sign-in code or redirect URL")
			}
		}
		if !o.NoBrowser && terminal {
			store.OpenURL = oauth.OpenBrowser
		}
		if o.Provider == "openai" {
			id, err := preferences.DeviceID(ctx, store.Dir)
			if err != nil {
				return err
			}
			store.DeviceID = id
		}
		return store.Login(ctx, o.Provider, stderr)
	}
	if !terminal {
		return errors.New("API key login requires a terminal")
	}
	key, err := readSecret(in, stderr, "API key")
	if err != nil {
		return err
	}
	return store.Save(ctx, o.Provider, oauth.Credential{Type: "api_key", Key: key})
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
