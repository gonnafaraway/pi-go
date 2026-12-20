package app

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

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

// AccountProviders lists stored entries for logout. Environment variables and
// keys in models.json cannot be revoked by deleting an auth.json entry.
func (c *controller) AccountProviders(logout bool) ([]string, error) {
	r, err := env.LoadRegistry(c.agentDir)
	if err != nil {
		return nil, err
	}
	if logout {
		return r.StoredProviders(), nil
	}
	providers := env.Providers()
	for p := range r.Custom {
		providers[p] = env.Provider{}
	}
	return slices.Sorted(maps.Keys(providers)), nil
}

func (c *controller) ChangeAccount(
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
		opts := authOptions{provider: provider, apiKey: apiKey}
		err = opts.login(ctx, store, in, out)
	}
	if err != nil {
		return err
	}
	return c.reloadAccount(provider)
}

// Invalidate both copies before reading the new profile. A failed reload
// must never let a later model switch resurrect a removed credential.
func (c *controller) reloadAccount(provider string) error {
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
	r, err := env.LoadRegistry(c.agentDir)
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

func requiresLogin(reg env.Registry, provider, url, key string, otherAuth bool) bool {
	preset := env.Providers()[provider]
	return preset.Key != "" && key == "" && !otherAuth && reg.Custom[provider].BaseURL == "" && url != ""
}
