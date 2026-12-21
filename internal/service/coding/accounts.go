package coding

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/integration/external/oauth"
	"github.com/gonnafaraway/pi-go/internal/integration/local/console"
)

// AccountProviders lists stored entries for logout. Environment variables and
// keys in models.json cannot be revoked by deleting an auth.json entry.
func (c *Controller) AccountProviders(logout bool) ([]string, error) {
	r, err := c.registry.Reload(c.agentDir)
	if err != nil {
		return nil, err
	}
	if logout {
		return r.StoredProviders(), nil
	}
	providers := config.Providers()
	for p := range r.Custom {
		providers[p] = config.Provider{}
	}
	return slices.Sorted(maps.Keys(providers)), nil
}

func (c *Controller) ChangeAccount(
	ctx context.Context,
	provider string,
	logout, apiKey bool,
	in *os.File,
	out io.Writer,
) error {
	if provider == "" || strings.ContainsFunc(provider, unicode.IsControl) {
		return errors.New("invalid provider name")
	}
	names, err := c.AccountProviders(logout)
	if err != nil {
		return err
	}
	if !slices.Contains(names, provider) {
		return errors.New("provider unavailable")
	}
	store := oauth.Store{Dir: c.agentDir}
	if logout {
		err = store.Save(ctx, provider, oauth.Credential{})
	} else {
		opts := console.LoginOptions{Provider: provider, APIKey: apiKey}
		err = opts.Login(ctx, store, in, out)
	}
	if err != nil {
		return err
	}
	return c.reloadAccount(provider)
}

// Invalidate both copies before reading the new profile. A failed reload
// must never let a later model switch resurrect a removed credential.
func (c *Controller) reloadAccount(provider string) error {
	var affected []*llm.Client
	for _, client := range []*llm.Client{&c.initial, c.client} {
		if client.Provider != provider || c.explicitAccess && provider == c.initial.Provider {
			continue
		}
		client.Key, client.Headers, client.Token = "", nil, loginRequired
		client.Bedrock.UseCredentialChain = false
		client.Bedrock.Profile = ""
		affected = append(affected, client)
	}
	r, err := c.registry.Reload(c.agentDir)
	c.registry = r
	c.initial.Lookup = r.LookupChat
	c.client.Lookup = r.LookupChat
	if err != nil {
		return err
	}
	for _, client := range affected {
		e, err := r.Resolve(provider, client.Model, "")
		if err != nil {
			return err
		}
		if client.BaseURL != e.URL {
			return fmt.Errorf("endpoint for %q changed, restart pi to use it", provider)
		}
		client.Key, client.Token, client.Headers, client.Bedrock = e.Key, e.Token, e.Headers, e.Bedrock
		if requiresLogin(r, provider, e.URL, e.Key, e.Token != nil || e.Bedrock.UseCredentialChain) {
			client.Token = loginRequired
		}
	}
	return nil
}

func loginRequired(context.Context) (string, error) {
	return "", errors.New("no credential configured, use /login or select another model with /model")
}

func requiresLogin(reg config.Registry, provider, url, key string, otherAuth bool) bool {
	preset := config.Providers()[provider]
	return preset.Key != "" && key == "" && !otherAuth && reg.BuiltinEndpoint(provider) && url != ""
}
