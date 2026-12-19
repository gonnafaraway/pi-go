// Package env resolves command-line options and provider credentials.
package env

import (
	"encoding/base64"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Options struct {
	AgentDir, Steering, FollowUp                                                              string
	Approve, Deny, NoPrompts, NoSkills, NoRetry                                               bool
	TUI                                                                                       string
	ContextWindow                                                                             int
	API, Thinking                                                                             string
	Images                                                                                    []agent.Block
	Export, Output, Name, Fork                                                                string
	MCP                                                                                       string
	NoMCP                                                                                     bool
	Prompts, Skills                                                                           string
	Provider, Model, Key, BaseURL, System, Append, Mode, Tools, Exclude, Session, Dir, Prompt string
	Print, NoTools, Continue, NoSession, Version, List, NoContext                             bool
}
type Provider struct{ URL, Key, Model string }

func DefaultAPI(provider string) string {
	switch provider {
	case "google":
		return "google-generative-ai"
	case "anthropic":
		return "anthropic-messages"
	default:
		return "openai-completions"
	}
}

func Providers() map[string]Provider {
	return map[string]Provider{
		"openai":     {"https://api.openai.com/v1", "OPENAI_API_KEY", "gpt-4o-mini"},
		"anthropic":  {"https://api.anthropic.com/v1", "ANTHROPIC_API_KEY", "claude-sonnet-4-5"},
		"google":     {"https://generativelanguage.googleapis.com/v1beta", "GEMINI_API_KEY", "gemini-2.5-flash"},
		"groq":       {"https://api.groq.com/openai/v1", "GROQ_API_KEY", "llama-3.3-70b-versatile"},
		"deepseek":   {"https://api.deepseek.com", "DEEPSEEK_API_KEY", "deepseek-chat"},
		"openrouter": {"https://openrouter.ai/api/v1", "OPENROUTER_API_KEY", "openai/gpt-4o-mini"},
		"mistral":    {"https://api.mistral.ai/v1", "MISTRAL_API_KEY", "mistral-small-latest"},
		"xai":        {"https://api.x.ai/v1", "XAI_API_KEY", "grok-3"},
		"ollama":     {"http://localhost:11434/v1", "", "qwen2.5-coder"},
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
		_, _ = fmt.Fprintln(stderr, "Usage: pi [options] [@file ...] [prompt]\nTrusted directories only. Default tools can run shell commands and modify files.")
		f.PrintDefaults()
	}
	f.StringVar(&o.AgentDir, "agent-dir", os.Getenv("PI_CODING_AGENT_DIR"), "user configuration directory")
	f.BoolVar(&o.Approve, "approve", false, "load project settings and resources for this run")
	f.BoolVar(&o.Approve, "a", false, "alias for --approve")
	f.BoolVar(&o.Deny, "no-approve", false, "skip project settings and resources")
	f.BoolVar(&o.Deny, "na", false, "alias for --no-approve")
	f.BoolVar(&o.NoSkills, "no-skills", false, "skip discovered skills")
	f.BoolVar(&o.NoPrompts, "no-prompt-templates", false, "skip discovered templates")
	f.StringVar(&o.Prompts, "prompt-template", "", "Markdown file or prompts directory")
	f.StringVar(&o.Skills, "skill", "", "SKILL.md file or skills directory")
	f.StringVar(&o.MCP, "mcp-config", "", "trusted MCP configuration file")
	f.BoolVar(&o.NoMCP, "no-mcp", false, "disable MCP servers")
	f.StringVar(&o.Export, "export", "", "export a session to HTML and exit")
	f.StringVar(&o.Fork, "fork", "", "copy an existing session into a new branch")
	f.StringVar(&o.Name, "name", "", "name this session")
	f.IntVar(&o.ContextWindow, "context-window", 0, "model context tokens for automatic compaction (0 disables)")
	f.StringVar(&o.TUI, "tui-mode", "fullscreen", "fullscreen or regular interactive terminal")
	f.StringVar(&o.API, "api", os.Getenv("PI_API"), "openai-completions, openai-responses, google-generative-ai or anthropic-messages")
	f.StringVar(&o.Thinking, "thinking", "off", "OpenAI reasoning effort (model-dependent)")
	f.StringVar(&o.Provider, "provider", os.Getenv("PI_PROVIDER"), "provider name")
	f.StringVar(&o.Model, "model", os.Getenv("PI_MODEL"), "model ID or provider/model")
	f.StringVar(&o.BaseURL, "base-url", os.Getenv("PI_BASE_URL"), "custom API root (supply a key explicitly)")
	f.StringVar(&o.Key, "api-key", "", "API key (prefer provider environment variable)")
	f.StringVar(&o.System, "system-prompt", "You are Pi, a coding assistant. Inspect relevant files before editing. Verify changes and report results concisely.", "system instructions")
	f.StringVar(&o.Append, "append-system-prompt", "", "extra instructions")
	f.StringVar(&o.Mode, "mode", "text", "text, json or rpc")
	f.StringVar(&o.Tools, "tools", "read,bash,edit,write", "comma-separated tool names")
	f.StringVar(&o.Tools, "t", "read,bash,edit,write", "alias for --tools")
	f.StringVar(&o.Exclude, "exclude-tools", "", "disable selected tools")
	f.StringVar(&o.Session, "session", "", "session JSONL file")
	f.StringVar(&o.Dir, "session-dir", os.Getenv("PI_SESSION_DIR"), "session directory")
	f.BoolVar(&o.NoSession, "no-session", false, "disable persistence")
	f.BoolVar(&o.NoContext, "no-context-files", false, "skip AGENTS.md")
	f.BoolVar(&o.NoTools, "no-tools", false, "disable all tools")
	f.BoolVar(&o.NoTools, "nt", false, "alias for --no-tools")
	f.BoolVar(&o.Print, "print", false, "exit after one response")
	f.BoolVar(&o.Print, "p", false, "alias for --print")
	f.BoolVar(&o.Continue, "continue", false, "continue latest session")
	f.BoolVar(&o.Continue, "c", false, "alias for --continue")
	f.BoolVar(&o.Version, "version", false, "show version")
	f.BoolVar(&o.Version, "v", false, "show version")
	f.BoolVar(&o.List, "list-models", false, "list provider presets")
	if err := f.Parse(argv); err != nil {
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
		return o, nil
	}
	if err := o.configure(f, ask); err != nil {
		return o, err
	}
	if o.TUI != "regular" && o.TUI != "fullscreen" {
		return o, fmt.Errorf("unknown tui mode %q", o.TUI)
	}
	if o.Mode != "text" && o.Mode != "json" && o.Mode != "rpc" {
		return o, fmt.Errorf("invalid mode %q", o.Mode)
	}
	if o.NoTools {
		o.Tools = ""
	}
	if o.Provider == "" {
		if p, m, ok := strings.Cut(o.Model, "/"); ok && Providers()[p].URL != "" {
			o.Provider = p
			o.Model = m
		}
	}
	if o.Provider == "" {
		o.Provider = "openai"
		if os.Getenv("OPENAI_API_KEY") == "" && os.Getenv("ANTHROPIC_API_KEY") != "" && o.BaseURL == "" {
			o.Provider = "anthropic"
		}
	}
	p, ok := Providers()[o.Provider]
	if !ok && o.BaseURL == "" {
		return o, fmt.Errorf("unknown provider %q", o.Provider)
	}
	if o.Model == "" {
		o.Model = p.Model
	}
	if o.BaseURL == "" {
		o.BaseURL = p.URL
		if o.Key == "" {
			o.Key = os.Getenv(p.Key)
		}
	} else if o.Key == "" {
		o.Key = os.Getenv("PI_API_KEY")
	}
	if o.API == "" {
		o.API = DefaultAPI(o.Provider)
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
	if !slices.Contains([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, o.Thinking) {
		return o, fmt.Errorf("invalid thinking level %q", o.Thinking)
	}
	if o.API == "anthropic-messages" && o.Thinking != "off" {
		return o, fmt.Errorf("thinking currently requires an OpenAI API")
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
				o.Images = append(o.Images, agent.Block{Type: "image", MIMEType: mime, Data: base64.StdEncoding.EncodeToString(b)})
				parts[i] = ""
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
