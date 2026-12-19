// Package env resolves command-line options and provider credentials.
package env

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/service/attachment"
)

type Options struct {
	NoThemes, NoBuiltinTools, Verbose                                                         bool
	ThemePaths                                                                                []string
	ShellPath, ShellCommandPrefix                                                             string
	Retry                                                                                     RetrySettings
	MaxTurns                                                                                  int
	ModelThinkingLevels                                                                       map[string]string
	limits                                                                                    TokenLimits
	overrides                                                                                 modelLimits
	scopedThinking                                                                            bool
	ExplicitMCP                                                                               bool
	DisabledBuiltins                                                                          map[string]bool
	Token                                                                                     func(context.Context) (string, error)
	ResourceDirs, ThemeFiles                                                                  []string
	Offline                                                                                   bool
	AutoCompact                                                                               bool
	ReserveTokens, KeepTokens                                                                 int
	Theme                                                                                     string
	Patterns                                                                                  string
	Scope                                                                                     []Selection
	ExplicitModel, ExplicitThinking                                                           bool
	Extensions                                                                                []string
	NoExtensions                                                                              bool
	Registry                                                                                  Registry
	Headers                                                                                   map[string]string
	Query                                                                                     string
	AgentDir, Steering, FollowUp                                                              string
	Approve, Deny, NoPrompts, NoSkills, NoRetry                                               bool
	TUI                                                                                       string
	ContextWindow                                                                             int
	API, Thinking                                                                             string
	Images                                                                                    []agent.Block
	Export, Output, Name, Fork, SessionID                                                     string
	MCP                                                                                       string
	NoMCP                                                                                     bool
	Prompts, Skills                                                                           string
	Provider, Model, Key, BaseURL, System, Append, Mode, Tools, Exclude, Session, Dir, Prompt string
	Print, NoTools, Continue, Resume, NoSession, Version, List, NoContext                     bool
}
type Provider struct{ URL, Key, Model string }

func DefaultAPI(provider string) string {
	switch provider {
	case "google":
		return "google-generative-ai"
	case "meta", "xai", "openai":
		return "openai-responses"
	case "anthropic", "minimax", "minimax-cn":
		return "anthropic-messages"
	default:
		return "openai-completions"
	}
}

func Providers() map[string]Provider {
	return map[string]Provider{
		"cerebras":       {"https://api.cerebras.ai/v1", "CEREBRAS_API_KEY", "gpt-oss-120b"},
		"ant-ling":       {"https://api.ant-ling.com/v1", "ANT_LING_API_KEY", "Ling-3.1-flash"},
		"baseten":        {"https://inference.baseten.co/v1", "BASETEN_API_KEY", "zai-org/GLM-5.3"},
		"huggingface":    {"https://router.huggingface.co/v1", "HF_TOKEN", "moonshotai/Kimi-K2.7-Code"},
		"github-copilot": {"https://api.individual.githubcopilot.com", "COPILOT_GITHUB_TOKEN", "gpt-5.3-codex"},
		"kimi-coding":    {"https://api.kimi.com/coding/v1", "KIMI_API_KEY", "kimi-for-coding"},
		"meta":           {"https://api.meta.ai/v1", "META_API_KEY", "muse-spark-1.3"},
		"minimax":        {"https://api.minimax.io/anthropic/v1", "MINIMAX_API_KEY", "MiniMax-M3"},
		"minimax-cn":     {"https://api.minimaxi.com/anthropic/v1", "MINIMAX_CN_API_KEY", "MiniMax-M3"},
		"moonshotai":     {"https://api.moonshot.ai/v1", "MOONSHOT_API_KEY", "kimi-k2.7-code"},
		"moonshotai-cn":  {"https://api.moonshot.cn/v1", "MOONSHOT_API_KEY", "kimi-k2.7-code"},
		"nvidia":         {"https://integrate.api.nvidia.com/v1", "NVIDIA_API_KEY", "nvidia/nemotron-3.5-super-vl-120b-a12b"},
		"together":       {"https://api.together.ai/v1", "TOGETHER_API_KEY", "moonshotai/Kimi-K3"},
		"xiaomi":         {"https://api.xiaomimimo.com/v1", "XIAOMI_API_KEY", "mimo-v2.6-pro"},
		"zai":            {"https://api.z.ai/api/coding/paas/v4", "ZAI_API_KEY", "glm-5.3"},
		"zai-coding-cn":  {"https://open.bigmodel.cn/api/coding/paas/v4", "ZAI_CODING_CN_API_KEY", "glm-5.3"},
		"openai":         {"https://api.openai.com/v1", "OPENAI_API_KEY", "gpt-6.2-sol"},
		"anthropic":      {"https://api.anthropic.com/v1", "ANTHROPIC_API_KEY", "claude-opus-5-5"},
		"google":         {"https://generativelanguage.googleapis.com/v1beta", "GEMINI_API_KEY", "gemini-4-argon"},
		"groq":           {"https://api.groq.com/openai/v1", "GROQ_API_KEY", "openai/gpt-oss-120b"},
		"deepseek":       {"https://api.deepseek.com", "DEEPSEEK_API_KEY", "deepseek-v4-pro"},
		"openrouter":     {"https://openrouter.ai/api/v1", "OPENROUTER_API_KEY", "moonshotai/kimi-k2.7-code"},
		"mistral":        {"https://api.mistral.ai/v1", "MISTRAL_API_KEY", "mistral-small-latest"},
		"xai":            {"https://api.x.ai/v1", "XAI_API_KEY", "grok-4.7"},
		"ollama":         {"http://localhost:11434/v1", "", "qwen2.5-coder"},
	}
}

func Parse(argv []string, stderr io.Writer) (Options, error) {
	return ParseWithTrust(argv, stderr, nil)
}

func ParseWithTrust(argv []string, stderr io.Writer, ask func(string) bool) (Options, error) {
	var o Options
	f := flag.NewFlagSet("pi", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: pi auth login|logout|check [provider]\n       pi install|list|remove|update [--local] [source]\n       pi [options] [@file ...] [prompt]\nTrusted directories only. Default tools can run shell commands and modify files.")
		f.PrintDefaults()
	}
	addExtension := func(file string) error { o.Extensions = append(o.Extensions, file); return nil }
	f.Func("extension", "load an explicit JavaScript or TypeScript extension", addExtension)
	f.Func("e", "alias for --extension", addExtension)
	f.BoolVar(&o.NoBuiltinTools, "no-builtin-tools", false, "disable default built-in tools")
	f.BoolVar(&o.NoBuiltinTools, "nbt", false, "alias for --no-builtin-tools")
	f.BoolVar(&o.NoContext, "nc", false, "alias for --no-context-files")
	f.BoolVar(&o.NoPrompts, "np", false, "alias for --no-prompt-templates")
	f.BoolVar(&o.NoSkills, "ns", false, "alias for --no-skills")
	f.StringVar(&o.Exclude, "xt", "", "alias for --exclude-tools")
	f.BoolVar(&o.Verbose, "verbose", false, "show startup resources on stderr")
	f.Func("theme", "load a theme file or directory (repeatable)", func(path string) error { o.ThemePaths = append(o.ThemePaths, path); return nil })
	f.BoolVar(&o.NoThemes, "no-themes", false, "disable automatic custom theme discovery")
	f.BoolVar(&o.Offline, "offline", os.Getenv("PI_OFFLINE") == "1", "use only cached packages")
	f.BoolVar(&o.NoExtensions, "no-extensions", false, "disable extensions")
	f.BoolVar(&o.NoExtensions, "ne", false, "alias for --no-extensions")
	f.StringVar(&o.AgentDir, "agent-dir", os.Getenv("PI_CODING_AGENT_DIR"), "user configuration directory")
	f.BoolVar(&o.Approve, "approve", false, "load project settings and resources for this run")
	f.BoolVar(&o.Approve, "a", false, "alias for --approve")
	f.BoolVar(&o.Deny, "no-approve", false, "skip project settings and resources")
	f.BoolVar(&o.Deny, "na", false, "alias for --no-approve")
	f.BoolVar(&o.NoSkills, "no-skills", false, "skip discovered skills")
	f.BoolVar(&o.NoPrompts, "no-prompt-templates", false, "skip discovered templates")
	f.Func("prompt-template", "Markdown file or prompts directory (repeatable)", appendPath(&o.Prompts))
	f.Func("skill", "SKILL.md file or skills directory (repeatable)", appendPath(&o.Skills))
	f.StringVar(&o.MCP, "mcp-config", "", "trusted MCP configuration file")
	f.BoolVar(&o.NoMCP, "no-mcp", false, "disable MCP servers")
	f.StringVar(&o.Export, "export", "", "export a session to HTML and exit")
	f.StringVar(&o.Fork, "fork", "", "copy an existing session into a new branch")
	f.StringVar(&o.SessionID, "session-id", "", "open or create a session by exact ID")
	f.StringVar(&o.Name, "n", "", "alias for --name")
	f.StringVar(&o.Name, "name", "", "name this session")
	f.IntVar(&o.MaxTurns, "max-turns", 0, "optional agent turn limit (0 for unlimited)")
	f.IntVar(&o.ContextWindow, "context-window", 0, "context window override (defaults to catalog, explicit 0 disables)")
	f.StringVar(&o.Theme, "use-theme", "", "terminal theme name or light/dark pair")
	f.StringVar(&o.TUI, "tui-mode", "fullscreen", "fullscreen or regular interactive terminal")
	f.StringVar(&o.API, "api", os.Getenv("PI_API"), "openai-completions, openai-responses, google-generative-ai or anthropic-messages")
	f.StringVar(&o.Thinking, "thinking", "off", "reasoning effort (model-dependent)")
	f.StringVar(&o.Provider, "provider", os.Getenv("PI_PROVIDER"), "provider name")
	f.StringVar(&o.Patterns, "models", "", "comma-separated model scope with optional :thinking levels")
	f.StringVar(&o.Model, "model", os.Getenv("PI_MODEL"), "model ID or provider/model")
	f.StringVar(&o.BaseURL, "base-url", os.Getenv("PI_BASE_URL"), "custom API root (supply a key explicitly)")
	f.StringVar(&o.Key, "api-key", "", "API key (prefer provider environment variable)")
	f.StringVar(&o.System, "system-prompt", "You are Pi, a coding assistant. Inspect relevant files before editing. Verify changes and report results concisely.", "system instructions")
	f.Func("append-system-prompt", "extra instructions or file (repeatable)", func(input string) error {
		if o.Append != "" {
			o.Append += "\n\n"
		}
		o.Append += promptSource(input, stderr)
		return nil
	})
	f.StringVar(&o.Mode, "mode", "text", "text, json or rpc")
	f.StringVar(&o.Tools, "tools", "read,bash,edit,write", "comma-separated tool names")
	f.StringVar(&o.Tools, "t", "read,bash,edit,write", "alias for --tools")
	f.StringVar(&o.Exclude, "exclude-tools", "", "disable selected tools")
	f.StringVar(&o.Session, "session", "", "session JSONL path or full or partial ID")
	f.StringVar(&o.Dir, "session-dir", os.Getenv("PI_SESSION_DIR"), "session directory")
	f.BoolVar(&o.NoSession, "no-session", false, "disable persistence")
	f.BoolVar(&o.NoContext, "no-context-files", false, "skip AGENTS.md")
	f.BoolVar(&o.NoTools, "no-tools", false, "disable all tools")
	f.BoolVar(&o.NoTools, "nt", false, "alias for --no-tools")
	f.BoolVar(&o.Print, "print", false, "exit after one response")
	f.BoolVar(&o.Print, "p", false, "alias for --print")
	f.BoolVar(&o.Resume, "resume", false, "choose a saved session")
	f.BoolVar(&o.Resume, "r", false, "alias for --resume")
	f.BoolVar(&o.Continue, "continue", false, "continue latest session")
	f.BoolVar(&o.Continue, "c", false, "alias for --continue")
	f.BoolVar(&o.Version, "version", false, "show version")
	f.BoolVar(&o.Version, "v", false, "show version")
	f.BoolVar(&o.List, "list-models", false, "search the offline chat model catalog")
	if err := f.Parse(orderedArgs(f, argv)); err != nil {
		return o, err
	}
	if o.Export != "" {
		if f.NArg() > 1 {
			return o, fmt.Errorf("expected one output path")
		}
		o.Output = f.Arg(0)
		return o, nil
	}
	if o.List || o.Version {
		o.Query = strings.Join(f.Args(), " ")
		return o, nil
	}
	var explicitID, explicitTools bool
	f.Visit(func(v *flag.Flag) {
		if v.Name == "system-prompt" {
			o.System = promptSource(o.System, stderr)
		}
		if v.Name == "tools" || v.Name == "t" {
			explicitTools = true
		}
		if v.Name == "session-id" {
			explicitID = true
		}
	})
	if explicitID && (o.SessionID == "" || o.Session != "" || o.Resume || o.Continue) {
		return o, errors.New("--session-id needs a nonempty ID and conflicts with --session, --resume and --continue")
	}
	if o.MaxTurns < 0 {
		return o, errors.New("max-turns cannot be negative")
	}
	o.ExplicitModel = o.Model != ""
	o.ExplicitMCP = o.MCP != ""
	if err := o.configure(f, ask); err != nil {
		return o, err
	}
	if o.TUI != "regular" && o.TUI != "fullscreen" {
		return o, fmt.Errorf("unknown tui mode %q", o.TUI)
	}
	if o.Mode != "text" && o.Mode != "json" && o.Mode != "rpc" {
		return o, fmt.Errorf("invalid mode %q", o.Mode)
	}
	o.Tools = toolList(strings.Split(o.Tools, ","))
	if o.NoTools || o.NoBuiltinTools && !explicitTools {
		o.Tools = ""
	}
	registry, err := LoadRegistry(o.AgentDir)
	if err != nil {
		return o, err
	}
	o.Registry = registry
	var level string
	o.Model, level = splitLevel(o.Model)
	if !o.ExplicitThinking && level != "" {
		o.Thinking = level
		o.ExplicitThinking = true
	}
	if o.Provider == "" {
		if p, m, ok := strings.Cut(o.Model, "/"); ok && registry.Has(p) {
			o.Provider = p
			o.Model = m
		}
	}
	if err := o.resolveScope(stderr); err != nil {
		return o, err
	}
	if o.Provider == "" {
		o.Provider = "openai"
		if !registry.Authenticated("openai") && registry.Authenticated("anthropic") && o.BaseURL == "" {
			o.Provider = "anthropic"
		}
	}
	p := Providers()[o.Provider]
	if o.BaseURL == "" {
		endpoint, err := registry.Resolve(o.Provider, o.Model, o.Key)
		if err != nil {
			return o, err
		}
		o.Token = endpoint.Token
		o.Model, o.BaseURL, o.Key, o.Headers = endpoint.Model, endpoint.URL, endpoint.Key, endpoint.Headers
		if o.API == "" {
			o.API = endpoint.API
		}
	} else {
		if o.Model == "" {
			o.Model = p.Model
		}
		if o.Key == "" {
			o.Key = os.Getenv("PI_API_KEY")
		}
	}
	if o.API == "" {
		o.API = DefaultAPI(o.Provider)
		if o.BaseURL != p.URL && o.Provider == "openai" {
			o.API = "openai-completions"
		}
	}
	if !slices.Contains([]string{"openai-completions", "openai-responses", "google-generative-ai", "anthropic-messages"}, o.API) {
		return o, fmt.Errorf("unknown API %q", o.API)
	}
	if o.Provider == "google" && o.API == "openai-completions" && o.BaseURL == p.URL {
		o.BaseURL += "/openai"
	}
	if o.Provider == "anthropic" && o.API != "anthropic-messages" {
		return o, fmt.Errorf("anthropic requires anthropic-messages")
	}
	o.ReserveTokens, o.KeepTokens = o.CompactionTokens(o.Provider, o.Model)
	if !o.ExplicitThinking && !o.scopedThinking && level == "" {
		if value := o.ModelThinkingLevels[o.Provider+"/"+o.Model]; value != "" {
			o.Thinking = value
		}
	}
	if !slices.Contains([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, o.Thinking) {
		return o, fmt.Errorf("invalid thinking level %q", o.Thinking)
	}
	if o.API == "anthropic-messages" {
		levels := catalog.AnthropicLevels(o.Provider, o.Model)
		o.Thinking = catalog.ClampLevel(levels, o.Thinking)
	}
	parts := f.Args()
	for i, s := range parts {
		if strings.HasPrefix(s, "@") && len(s) > 1 {
			b, err := os.ReadFile(s[1:])
			if err != nil {
				return o, err
			}
			mime := http.DetectContentType(b)
			if slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, mime) {
				block, note, err := attachment.Prepare(b, mime)
				if err != nil {
					return o, err
				}
				o.Images = append(o.Images, block)
				parts[i] = note
				continue
			}
			parts[i] = fmt.Sprintf("<file name=%q>\n%s\n</file>\n", s[1:], b)
		}
	}
	o.Prompt = strings.TrimSpace(strings.Join(parts, " "))
	if o.Prompt == "" && len(o.Images) > 0 {
		o.Prompt = "Describe the attached image(s)."
	}
	return o, nil
}
