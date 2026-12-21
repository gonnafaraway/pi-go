package env

import (
	"maps"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// Keep the order of defaultModelPerProvider in Pi's model-resolver.ts.
// The order is significant when a profile has several accounts.
var providerPriority = [...]string{
	"amazon-bedrock",
	"ant-ling",
	"anthropic",
	"openai",
	"azure",
	"openai-codex",
	"radius",
	"nvidia",
	"deepseek",
	"google",
	"google-vertex",
	"google-ai-ultra",
	"github-copilot",
	"openrouter",
	"vercel-ai-gateway",
	"xai",
	"groq",
	"cerebras",
	"zai",
	"zai-coding-cn",
	"mistral",
	"minimax",
	"minimax-cn",
	"moonshotai",
	"moonshotai-cn",
	"huggingface",
	"fireworks",
	"together",
	"baseten",
	"opencode",
	"opencode-go",
	"kimi-coding",
	"meta",
	"cloudflare-workers-ai",
	"cloudflare-ai-gateway",
	"qwen-token-plan",
	"qwen-token-plan-cn",
	"qwen-token-plan-individual",
	"qwen-token-plan-individual-cn",
	"xiaomi",
	"xiaomi-token-plan-cn",
	"xiaomi-token-plan-ams",
	"xiaomi-token-plan-sgp",
}

func (r Registry) defaultChat(provider string) string {
	if id := r.recommended(provider); id != "" {
		return id
	}
	id := providerPresets[provider].Model
	// Pi defers the Ultra fallback until its preferred model is available.
	if provider == "google-ai-ultra" {
		id = "gemini-helium"
	}
	if _, ok := r.LookupChat(provider, id); ok {
		return id
	}
	return ""
}

func (r Registry) initialModel() catalog.Selection {
	var fallback catalog.Selection
	for _, provider := range providerPriority {
		if !r.Authenticated(provider) {
			continue
		}
		if id := r.defaultChat(provider); id != "" {
			return catalog.Selection{Provider: provider, ID: id}
		}
		if fallback.Provider == "" {
			fallback = r.firstChat(provider)
		}
	}
	for _, provider := range slices.Sorted(maps.Keys(r.Custom)) {
		if !r.Authenticated(provider) {
			continue
		}
		if recommended := r.recommended(provider); recommended != "" {
			return catalog.Selection{Provider: provider, ID: recommended}
		}
		if fallback.Provider == "" {
			fallback = r.firstChat(provider)
		}
	}
	if fallback.Provider == "" {
		for _, provider := range slices.Sorted(maps.Keys(r.virtuals)) {
			if r.Authenticated(provider) {
				return r.firstChat(provider)
			}
		}
	}
	return fallback
}

func (r Registry) firstChat(provider string) catalog.Selection {
	for m := range r.ChatModels(provider) {
		return catalog.Selection{Provider: provider, ID: m.ID}
	}
	return catalog.Selection{}
}

func (o *Options) chooseInitialProvider() {
	if o.Provider != "" {
		return
	}
	// A bare key or URL belongs to the default OpenAI-compatible endpoint.
	// Never redirect it based on the other accounts in the user's profile.
	if o.Key == "" && o.BaseURL == "" && o.API == "" {
		if selected := o.Registry.initialModel(); selected.Provider != "" {
			o.Provider, o.Model = selected.Provider, selected.ID
			return
		}
	}
	o.Provider = "openai"
}
