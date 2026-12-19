// Package env resolves command-line options and provider credentials.
package env

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

type Options struct {
	Export, Output, Name, Fork                                                                string
	MCP                                                                                       string
	NoMCP                                                                                     bool
	Prompts, Skills                                                                           string
	Provider, Model, Key, BaseURL, System, Append, Mode, Tools, Exclude, Session, Dir, Prompt string
	Print, NoTools, Continue, NoSession, Version, List, NoContext                             bool
}
type Provider struct{ URL, Key, Model string }

func Providers() map[string]Provider {
	return map[string]Provider{
		"openai":     {"https://api.openai.com/v1", "OPENAI_API_KEY", "gpt-4o-mini"},
		"anthropic":  {"https://api.anthropic.com/v1", "ANTHROPIC_API_KEY", "claude-sonnet-4-5"},
		"google":     {"https://generativelanguage.googleapis.com/v1beta/openai", "GEMINI_API_KEY", "gemini-2.5-flash"},
		"groq":       {"https://api.groq.com/openai/v1", "GROQ_API_KEY", "llama-3.3-70b-versatile"},
		"deepseek":   {"https://api.deepseek.com", "DEEPSEEK_API_KEY", "deepseek-chat"},
		"openrouter": {"https://openrouter.ai/api/v1", "OPENROUTER_API_KEY", "openai/gpt-4o-mini"},
		"mistral":    {"https://api.mistral.ai/v1", "MISTRAL_API_KEY", "mistral-small-latest"},
		"xai":        {"https://api.x.ai/v1", "XAI_API_KEY", "grok-3"},
		"ollama":     {"http://localhost:11434/v1", "", "qwen2.5-coder"},
	}
}

func Parse(argv []string, stderr io.Writer) (Options, error) {
	var o Options
	f := flag.NewFlagSet("pi", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: pi [options] [@file ...] [prompt]\nTrusted directories only. Default tools can run shell commands and modify files.")
		f.PrintDefaults()
	}
	f.StringVar(&o.Prompts, "prompt-template", "", "Markdown file or prompts directory")
	f.StringVar(&o.Skills, "skill", "", "SKILL.md file or skills directory")
	f.StringVar(&o.MCP, "mcp-config", "", "trusted stdio MCP configuration file")
	f.BoolVar(&o.NoMCP, "no-mcp", false, "disable MCP servers")
	f.StringVar(&o.Export, "export", "", "export a session to HTML and exit")
	f.StringVar(&o.Fork, "fork", "", "copy an existing session into a new branch")
	f.StringVar(&o.Name, "name", "", "name this session")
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
	parts := f.Args()
	for i, s := range parts {
		if strings.HasPrefix(s, "@") && len(s) > 1 {
			b, err := os.ReadFile(s[1:])
			if err != nil {
				return o, err
			}
			parts[i] = fmt.Sprintf("<file name=%q>\n%s\n</file>\n", s[1:], b)
		}
	}
	o.Prompt = strings.Join(parts, " ")
	return o, nil
}
