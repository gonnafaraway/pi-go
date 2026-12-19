package env

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

type CustomProvider struct {
	BaseURL, API, APIKey string
	Headers              map[string]string
	Models               []catalog.Model
}

type credential = oauth.Credential

type Registry struct {
	dir    string
	Custom map[string]CustomProvider `json:"providers"`
	keys   map[string]credential
}
type Endpoint struct {
	Token                func(context.Context) (string, error)
	URL, Model, Key, API string
	Headers              map[string]string
}

func LoadRegistry(dir string) (Registry, error) {
	r := Registry{dir: dir}
	if err := readJSON(filepath.Join(dir, "models.json"), &r); err != nil {
		return Registry{}, err
	}
	if err := readJSON(filepath.Join(dir, "auth.json"), &r.keys); err != nil {
		return Registry{}, err
	}
	return r, nil
}

func supportsAccount(provider string) bool {
	return provider == "openrouter" || provider == "kimi-coding" || provider == "github-copilot"
}

func (r Registry) Has(name string) bool {
	_, builtIn := Providers()[name]
	_, custom := r.Custom[name]
	return builtIn || custom
}

func (r Registry) Authenticated(provider string) bool {
	p := Providers()[provider]
	c := r.Custom[provider]
	key := r.keys[provider]
	if provider == "azure" {
		if _, err := azure.BaseURL(c.BaseURL); err != nil {
			return false
		}
		return c.APIKey != "" || key.Type == "api_key" && key.Key != "" ||
			c.BaseURL == "" && os.Getenv(p.Key) != ""
	}
	return key.Type == "oauth" && key.Access != "" && supportsAccount(provider) && c.BaseURL == "" ||
		p.Key != "" && os.Getenv(p.Key) != "" ||
		key.Type == "api_key" && key.Key != "" ||
		c.BaseURL != "" ||
		c.APIKey != ""
}

// Only literal strings and environment interpolation are accepted. A command
// reference must never be treated as an API key or silently executed.
func expandValue(value string) (string, error) {
	if strings.HasPrefix(value, "!") {
		return "", errors.New("command-based credentials are unsupported")
	}
	if strings.HasPrefix(value, "$!") {
		return value[1:], nil
	}
	var missing string
	v := os.Expand(value, func(name string) string {
		if name == "$" {
			return "$"
		}
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = name
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("missing environment variable %q", missing)
	}
	return v, nil
}

func (r Registry) Resolve(provider, id, explicit string) (Endpoint, error) {
	preset := Providers()[provider]
	custom := r.Custom[provider]
	if provider == "azure" && custom.BaseURL == "" {
		base, err := azure.BaseURL("")
		if err != nil {
			return Endpoint{}, err
		}
		preset.URL = base
	}
	e := Endpoint{URL: preset.URL, Model: id, API: DefaultAPI(provider), Headers: map[string]string{}}
	if custom.BaseURL != "" {
		e.URL = custom.BaseURL
	}
	parsed, err := url.Parse(e.URL)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return Endpoint{}, fmt.Errorf("unknown provider or invalid endpoint for %q", provider)
	}
	if custom.API != "" {
		e.API = custom.API
	}
	if e.Model == "" {
		e.Model = preset.Model
	}
	if (provider == "github-copilot" || provider == "azure") && custom.API == "" {
		if meta, ok := catalog.Lookup(provider, e.Model); ok {
			e.API = meta.API
		}
	}
	for _, m := range custom.Models {
		if m.Type != "" && m.Type != "chat" {
			continue
		}
		if e.Model == "" {
			e.Model = m.ID
		}
		if m.ID == e.Model && m.API != "" {
			e.API = m.API
		}
	}
	for k, v := range custom.Headers {
		value, err := expandValue(v)
		if err != nil {
			return Endpoint{}, err
		}
		e.Headers[k] = value
	}
	cred := r.keys[provider]
	switch {
	case explicit != "":
		e.Key = explicit
	case cred.Type == "oauth" && supportsAccount(provider) && custom.BaseURL == "" && preset.URL == e.URL:
		store := oauth.Store{Dir: r.dir}
		e.Token = func(ctx context.Context) (string, error) { return store.Token(ctx, provider, 30*time.Second, true) }
	case cred.Type == "api_key" && cred.Key != "":
		e.Key, err = expandValue(cred.Key)
	case custom.APIKey != "":
		e.Key, err = expandValue(custom.APIKey)
	case preset.URL == e.URL:
		e.Key = os.Getenv(preset.Key)
	}
	if err != nil {
		return Endpoint{}, err
	}
	if provider != "github-copilot" && e.API == "anthropic-messages" &&
		!strings.HasSuffix(strings.TrimRight(e.URL, "/"), "/v1") {
		e.URL = strings.TrimRight(e.URL, "/") + "/v1"
	}
	return e, nil
}
