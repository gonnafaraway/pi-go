package model

import (
	"slices"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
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

type Defaults interface {
	Authenticated(string) bool
	DefaultChat(string) string
	Recommended(string) string
	FirstChat(string) catalog.Selection
}

func Initial(r Defaults, custom, virtual []string) catalog.Selection {
	var fallback catalog.Selection
	for _, provider := range providerPriority {
		if !r.Authenticated(provider) {
			continue
		}
		if id := r.DefaultChat(provider); id != "" {
			return catalog.Selection{Provider: provider, ID: id}
		}
		if fallback.Provider == "" {
			fallback = r.FirstChat(provider)
		}
	}
	for _, provider := range custom {
		if !r.Authenticated(provider) {
			continue
		}
		if recommended := r.Recommended(provider); recommended != "" {
			return catalog.Selection{Provider: provider, ID: recommended}
		}
		if fallback.Provider == "" {
			fallback = r.FirstChat(provider)
		}
	}
	if fallback.Provider == "" {
		for _, provider := range virtual {
			if r.Authenticated(provider) {
				return r.FirstChat(provider)
			}
		}
	}
	return fallback
}

// Priority returns a private copy of the account selection order.
func Priority() []string { return slices.Clone(providerPriority[:]) }

// SelectDefault never routes an explicit endpoint or secret to a stored account.
func (o *Request) SelectDefault(explicitAPI bool, initial func() catalog.Selection) {
	if o.Provider != "" {
		return
	}
	if !o.HasKey && !o.HasEndpoint && !explicitAPI {
		if choice := initial(); choice.Provider != "" {
			o.Provider, o.Model = choice.Provider, choice.ID
			return
		}
	}
	o.Provider = "openai"
}
