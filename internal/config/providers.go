package config

import (
	"maps"
	"os"
	"strings"
)

type Provider struct{ URL, Key, Model string }

func DefaultAPI(provider string) string {
	switch provider {
	case "openai-codex":
		return "openai-codex-responses"
	case "google-ai-ultra":
		return "google-interactions"
	case "amazon-bedrock":
		return "bedrock-converse-stream"
	case "mistral":
		return "mistral-conversations"
	case "azure":
		return "azure-openai-responses"
	case "radius":
		return "pi-messages"
	case "google-vertex":
		return "google-vertex"
	case "google":
		return "google-generative-ai"
	case "meta", "xai", "openai":
		return "openai-responses"
	case "anthropic", "minimax", "minimax-cn", "vercel-ai-gateway":
		return "anthropic-messages"
	default:
		return "openai-completions"
	}
}

// Providers returns an independent snapshot for callers that add custom entries.
func Providers() map[string]Provider { return maps.Clone(providerPresets) }

var providerPresets = map[string]Provider{
	"openai-codex": {"https://chatgpt.com/backend-api", "PI_CODEX_ACCESS_TOKEN", "gpt-6.2-sol"},
	"google-ai-ultra": {
		"https://generativelanguage.googleapis.com/v1beta",
		"GOOGLE_AI_ULTRA_ACCESS_TOKEN",
		"gemini-4-neon",
	},
	"amazon-bedrock": {
		"https://bedrock-runtime.us-east-1.amazonaws.com",
		"AWS_BEARER_TOKEN_BEDROCK",
		"us.anthropic.claude-opus-5-5",
	},
	"google-vertex": {vertexRoot, "GOOGLE_CLOUD_API_KEY", "gemini-4-argon"},
	"fireworks": {
		"https://api.fireworks.ai/inference/v1",
		"FIREWORKS_API_KEY",
		"accounts/fireworks/models/kimi-k3",
	},
	"opencode": {"https://opencode.ai/inference/openai/v1", "OPENCODE_API_KEY", "kimi-k3.1-pro"},
	"opencode-go": {
		"https://opencode.ai/inference/go/openai/v1",
		"OPENCODE_API_KEY",
		"kimi-k3.1-pro",
	},
	"vercel-ai-gateway": {"https://ai-gateway.vercel.sh/v1", "AI_GATEWAY_API_KEY", "zai/glm-5.3"},
	"cloudflare-workers-ai": {
		"https://api.cloudflare.com/client/v4/accounts/{CLOUDFLARE_ACCOUNT_ID}/ai/v1",
		"CLOUDFLARE_API_KEY",
		"@cf/zai-org/glm-5.3",
	},
	"cloudflare-ai-gateway": {
		"https://gateway.ai.cloudflare.com/v1/{CLOUDFLARE_ACCOUNT_ID}/{CLOUDFLARE_GATEWAY_ID}/compat",
		"CLOUDFLARE_API_KEY",
		"workers-ai/@cf/zai-org/glm-5.3",
	},
	"qwen-token-plan": {
		"https://token-plan.maas.qwencloudapi.com/compatible-mode/v1",
		"QWEN_TOKEN_PLAN_TEAM_API_KEY",
		"qwen3.8-max",
	},
	"qwen-token-plan-cn": {
		"https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1",
		"QWEN_TOKEN_PLAN_TEAM_CN_API_KEY",
		"qwen3.8-max",
	},
	"qwen-token-plan-individual": {
		"https://token-plan.maas.qwencloudapi.com/compatible-mode/v1",
		"QWEN_TOKEN_PLAN_INDIVIDUAL_API_KEY",
		"qwen3.8-max",
	},
	"qwen-token-plan-individual-cn": {
		"https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1",
		"QWEN_TOKEN_PLAN_INDIVIDUAL_CN_API_KEY",
		"qwen3.8-max",
	},
	"xiaomi-token-plan-ams": {
		"https://token-plan-ams.xiaomimimo.com/v1",
		"XIAOMI_TOKEN_PLAN_AMS_API_KEY",
		"mimo-v2.6-pro",
	},
	"xiaomi-token-plan-cn": {
		"https://token-plan-cn.xiaomimimo.com/v1",
		"XIAOMI_TOKEN_PLAN_CN_API_KEY",
		"mimo-v2.6-pro",
	},
	"xiaomi-token-plan-sgp": {
		"https://token-plan-sgp.xiaomimimo.com/v1",
		"XIAOMI_TOKEN_PLAN_SGP_API_KEY",
		"mimo-v2.6-pro",
	},
	"azure":       {"", "AZURE_OPENAI_API_KEY", "gpt-6.2-sol"},
	"radius":      {"https://radius.pi.dev/v1", "RADIUS_API_KEY", "deepseek-v4.1-flash"},
	"cerebras":    {"https://api.cerebras.ai/v1", "CEREBRAS_API_KEY", "gpt-oss-120b"},
	"ant-ling":    {"https://api.ant-ling.com/v1", "ANT_LING_API_KEY", "Ling-3.1-flash"},
	"baseten":     {"https://inference.baseten.co/v1", "BASETEN_API_KEY", "zai-org/GLM-5.3"},
	"huggingface": {"https://router.huggingface.co/v1", "HF_TOKEN", "moonshotai/Kimi-K2.7-Code"},
	"github-copilot": {
		"https://api.individual.githubcopilot.com",
		"COPILOT_GITHUB_TOKEN",
		"gpt-6.1-sol",
	},
	"kimi-coding":   {"https://api.kimi.com/coding/v1", "KIMI_API_KEY", "kimi-for-coding"},
	"meta":          {"https://api.meta.ai/v1", "META_API_KEY", "muse-spark-1.3"},
	"minimax":       {"https://api.minimax.io/anthropic/v1", "MINIMAX_API_KEY", "MiniMax-M3"},
	"minimax-cn":    {"https://api.minimaxi.com/anthropic/v1", "MINIMAX_CN_API_KEY", "MiniMax-M3"},
	"moonshotai":    {"https://api.moonshot.ai/v1", "MOONSHOT_API_KEY", "kimi-k2.7-code"},
	"moonshotai-cn": {"https://api.moonshot.cn/v1", "MOONSHOT_API_KEY", "kimi-k2.7-code"},
	"nvidia": {
		"https://integrate.api.nvidia.com/v1",
		"NVIDIA_API_KEY",
		"nvidia/nemotron-3.5-super-vl-120b-a12b",
	},
	"together":      {"https://api.together.ai/v1", "TOGETHER_API_KEY", "moonshotai/Kimi-K3"},
	"xiaomi":        {"https://api.xiaomimimo.com/v1", "XIAOMI_API_KEY", "mimo-v2.6-pro"},
	"zai":           {"https://api.z.ai/api/coding/paas/v4", "ZAI_API_KEY", "glm-5.3"},
	"zai-coding-cn": {"https://open.bigmodel.cn/api/coding/paas/v4", "ZAI_CODING_CN_API_KEY", "glm-5.3"},
	"openai":        {"https://api.openai.com/v1", "OPENAI_API_KEY", "gpt-6.2-sol"},
	"anthropic":     {"https://api.anthropic.com/v1", "ANTHROPIC_API_KEY", "claude-opus-5-5"},
	"google":        {"https://generativelanguage.googleapis.com/v1beta", "GEMINI_API_KEY", "gemini-4-argon"},
	"groq":          {"https://api.groq.com/openai/v1", "GROQ_API_KEY", "openai/gpt-oss-120b"},
	"deepseek":      {"https://api.deepseek.com", "DEEPSEEK_API_KEY", "deepseek-v4-pro"},
	"openrouter":    {"https://openrouter.ai/api/v1", "OPENROUTER_API_KEY", "moonshotai/kimi-k2.7-code"},
	"mistral":       {"https://api.mistral.ai/v1", "MISTRAL_API_KEY", "mistral-medium-latest"},
	"xai":           {"https://api.x.ai/v1", "XAI_API_KEY", "grok-4.7"},
	"ollama":        {"http://localhost:11434/v1", "", "qwen2.5-coder"},
}

func (p Provider) envKey() string {
	if key := os.Getenv(p.Key); key != "" {
		return key
	}
	if !strings.HasPrefix(p.Key, "QWEN_TOKEN_PLAN_") {
		return ""
	}
	if strings.HasSuffix(p.Key, "_CN_API_KEY") {
		return os.Getenv("QWEN_TOKEN_PLAN_CN_API_KEY")
	}
	return os.Getenv("QWEN_TOKEN_PLAN_API_KEY")
}
