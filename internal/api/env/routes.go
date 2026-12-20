package env

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/modelstore"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

// ModelRoutes identifies providers whose chat models use multiple wire protocols.
func ModelRoutes(provider string) bool {
	switch provider {
	case "amazon-bedrock",
		"azure",
		"github-copilot",
		"cloudflare-ai-gateway",
		"fireworks",
		"opencode",
		"opencode-go",
		"openrouter":
		return true
	default:
		return false
	}
}

// ModelRoute takes URLs only from bundled metadata. Custom model definitions
// cannot redirect a built-in provider's credentials.
func (r Registry) ModelRoute(provider, id string) (string, string, error) {
	base := providerPresets[provider].URL
	api := DefaultAPI(provider)
	if ModelRoutes(provider) {
		if m, ok := catalog.Lookup(provider, id); ok {
			api = m.API
			if m.BaseURL != "" {
				base = m.BaseURL
			}
		}
	}
	var err error
	switch provider {
	case "radius":
		base, err = oauth.RadiusOrigin()
		base += "/v1"
	case "openrouter":
		if region, ok := modelstore.RouterEndpoint(r.Custom[provider].BaseURL); ok && r.Custom[provider].BaseURL != "" {
			base = region
		}
	case "amazon-bedrock":
		base, err = bedrock.Endpoint(id, r.keys[provider].Env["AWS_PROFILE"], base)
	case "azure":
		base, err = azure.BaseURL("")
	case "cloudflare-workers-ai", "cloudflare-ai-gateway":
		base, err = cloudflareURL(base, r.keys[provider].Env)
	}
	if err != nil {
		return "", "", err
	}
	return api, chatBase(provider, api, base), nil
}

func chatBase(provider, api, base string) string {
	if provider != "github-copilot" && api == "anthropic-messages" &&
		!strings.HasSuffix(strings.TrimRight(base, "/"), "/v1") {
		return strings.TrimRight(base, "/") + "/v1"
	}
	return base
}

var cloudflareID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func cloudflareURL(base string, env map[string]string) (string, error) {
	for _, name := range []string{"CLOUDFLARE_ACCOUNT_ID", "CLOUDFLARE_GATEWAY_ID"} {
		token := "{" + name + "}"
		if !strings.Contains(base, token) {
			continue
		}
		value, ok := env[name]
		if !ok {
			value = os.Getenv(name)
		}
		if !cloudflareID.MatchString(value) {
			return "", fmt.Errorf("missing or invalid %s", name)
		}
		base = strings.ReplaceAll(base, token, value)
	}
	return base, nil
}
