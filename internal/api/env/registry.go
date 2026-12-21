package env

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/modelstore"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

type CustomProvider struct {
	modelHeaders         map[string]map[string]string
	defaults             catalog.ChatOverride
	ModelOverrides       map[string]catalog.ChatOverride `json:"modelOverrides,omitempty"`
	BaseURL, API, APIKey string
	Headers              map[string]string
	Models               []catalog.Model
}

// Chat returns the first matching chat definition, or the first chat if id is empty.
func (p CustomProvider) Chat(id string) (catalog.Model, bool) {
	for _, m := range p.Models {
		if m.ID != "" && (id == "" || id == m.ID) && (m.Type == "" || m.Type == "chat") {
			return m, true
		}
	}
	return catalog.Model{}, false
}

type credential struct {
	oauth.Credential
	Env map[string]string `json:"env,omitempty"`
}

type Registry struct {
	virtuals        map[string][]catalog.Model
	Remote          *modelstore.Store `json:"-"`
	dir             string
	recommendations map[string]string
	registrations   []catalog.Registration
	Custom          map[string]CustomProvider `json:"providers"`
	keys            map[string]credential
}
type Endpoint struct {
	Bedrock              bedrock.Options
	Token                func(context.Context) (string, error)
	URL, Model, Key, API string
	Headers              map[string]string
}

func LoadRegistry(dir string) (Registry, error) {
	r := Registry{dir: dir, Remote: modelstore.Open(dir)}
	if err := readJSON(filepath.Join(dir, "models.json"), &r); err != nil {
		return Registry{}, err
	}
	if err := readJSON(filepath.Join(dir, "auth.json"), &r.keys); err != nil {
		return Registry{}, err
	}
	return r, nil
}

func (r Registry) StoredProviders() []string { return slices.Sorted(maps.Keys(r.keys)) }

func (r Registry) Has(name string) bool {
	_, builtIn := providerPresets[name]
	_, custom := r.Custom[name]
	return builtIn || custom || len(r.virtuals[name]) != 0
}

func (r Registry) Authenticated(provider string) bool {
	if r.virtualOnly(provider) {
		return true
	}
	p := providerPresets[provider]
	if provider == "typesafe" && r.BuiltinEndpoint(provider) && os.Getenv("TYPESAFE_API_KEY") != "" {
		return true
	}
	if provider == "openrouter" && r.BuiltinEndpoint(provider) {
		return r.routerKey() != ""
	}
	c := r.Custom[provider]
	key := r.keys[provider]
	if provider == "amazon-bedrock" && c.BaseURL == "" && bedrock.Available(key.Env["AWS_PROFILE"]) {
		return true
	}
	if provider == "google-vertex" && c.BaseURL == "" {
		_, err := r.Resolve(provider, "", "")
		return err == nil
	}
	if (provider == "cloudflare-workers-ai" || provider == "cloudflare-ai-gateway") && c.BaseURL == "" {
		if _, err := cloudflareURL(p.URL, key.Env); err != nil {
			return false
		}
	}
	if provider == "azure" {
		if _, err := azure.BaseURL(c.BaseURL); err != nil {
			return false
		}
		return c.APIKey != "" || key.Type == "api_key" && key.Key != "" ||
			c.BaseURL == "" && p.envKey() != ""
	}
	return key.Type == "oauth" && key.Access != "" && oauth.SupportsLogin(provider) && c.BaseURL == "" ||
		p.Key != "" && p.envKey() != "" ||
		key.Type == "api_key" && key.Key != "" ||
		c.BaseURL != "" ||
		c.APIKey != ""
}

var ErrMissingVariable = errors.New("missing environment variable")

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
		return "", fmt.Errorf("%w %q", ErrMissingVariable, missing)
	}
	return v, nil
}

func (r Registry) Resolve(provider, id, explicit string) (Endpoint, error) {
	if id == "" && r.virtualOnly(provider) {
		id = r.virtuals[provider][0].ID
	}
	if r.IsVirtual(provider, id) {
		return Endpoint{API: catalog.VirtualAPI, Model: id}, nil
	}
	preset := providerPresets[provider]
	custom := r.Custom[provider]
	if id == "" {
		id = preset.Model
		if recommended := r.recommended(provider); recommended != "" && (provider != "radius" || explicit == "") {
			id = recommended
		} else if id == "" {
			if m, ok := custom.Chat(""); ok {
				id = m.ID
			}
		}
		if provider == "radius" {
			if _, found := r.LookupChat(provider, id); !found {
				id = r.firstChat(provider).ID
			}
		}
		if provider == "openrouter" && explicit == "" && !r.routerModels().Allows(provider, id) {
			id = r.firstChat(provider).ID
			if id == "" {
				return Endpoint{}, errors.New("no available OpenRouter chat model")
			}
		}
	}
	e := Endpoint{Model: id, URL: custom.BaseURL, API: DefaultAPI(provider), Headers: map[string]string{}}
	if r.BuiltinEndpoint(provider) {
		api, base, err := r.ModelRoute(provider, id)
		if err != nil {
			return Endpoint{}, err
		}
		e.API, e.URL = api, base
	}
	if custom.API != "" {
		e.API = custom.API
	}
	if m, ok := custom.Chat(e.Model); ok {
		e.Model = m.ID
		if m.API != "" {
			e.API = m.API
		}
	}
	return r.withAccess(provider, explicit, e)
}

func (r Registry) withAccess(provider, explicit string, e Endpoint) (Endpoint, error) {
	custom := r.Custom[provider]
	parsed, err := url.Parse(e.URL)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return Endpoint{}, fmt.Errorf("unknown provider or invalid endpoint for %q", provider)
	}
	headers := custom.Headers
	if modelHeaders := custom.modelHeaders[e.Model]; len(modelHeaders) > 0 {
		headers = make(map[string]string, len(custom.Headers)+len(modelHeaders))
		maps.Copy(headers, custom.Headers)
		maps.Copy(headers, modelHeaders)
	}
	for k, v := range headers {
		value, err := expandValue(v)
		if err != nil {
			return Endpoint{}, err
		}
		e.Headers[k] = value
	}
	cred := r.keys[provider]
	if provider == "radius" && explicit == "" && cred.Type != "" {
		if err := cred.CheckRadiusOrigin(parsed.Scheme + "://" + parsed.Host); err != nil {
			return Endpoint{}, err
		}
	}
	switch {
	case explicit != "":
		e.Key = explicit
	case cred.Type == "oauth" && oauth.SupportsLogin(provider) && r.BuiltinEndpoint(provider):
		if provider == "openai" && (e.API != "openai-responses" || e.URL != "https://api.openai.com/v1") {
			return Endpoint{}, errors.New("ChatGPT sign-in requires the OpenAI Responses endpoint")
		}
		store := oauth.Store{Dir: r.dir}
		if provider == "radius" {
			store.RadiusGateway = parsed.Scheme + "://" + parsed.Host
		}
		e.Token = func(ctx context.Context) (string, error) { return store.Token(ctx, provider, 30*time.Second, true) }
	case cred.Type == "api_key" && cred.Key != "":
		e.Key, err = expandValue(cred.Key)
	case custom.APIKey != "":
		e.Key, err = expandValue(custom.APIKey)
	case r.BuiltinEndpoint(provider):
		e.Key = providerPresets[provider].envKey()
		if provider == "typesafe" {
			e.Key = os.Getenv("TYPESAFE_API_KEY")
		}
	}
	if err != nil {
		return Endpoint{}, err
	}
	if provider == "google-vertex" && custom.BaseURL == "" {
		if err := r.vertexTransport(&e); err != nil {
			return Endpoint{}, err
		}
	}
	if provider == "amazon-bedrock" && custom.BaseURL == "" && e.Key == "" {
		e.Bedrock.Profile = cred.Env["AWS_PROFILE"]
		e.Bedrock.UseCredentialChain = true
	}
	e.URL = chatBase(provider, e.API, e.URL)
	return e, nil
}
