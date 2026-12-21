// Package config resolves command-line options and provider credentials.
package config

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
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/external/bedrock"
	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
	"github.com/gonnafaraway/pi-go/internal/service/attachment"
)

// Options holds the merged command line, profile and trusted project settings.
type Options struct {
	MetricsFile, TaskID, ExpectedTools, VerifyCommand, ComplexModel string
	ResponseContinuation, ResumeStream, PromptCaching               bool
	HTTPIdleTimeout                                                 time.Duration
	WebSocketConnectTimeout                                         *time.Duration
	Display                                                         DisplayOptions
	ImagePolicy                                                     *attachment.Policy
	BlockImages                                                     bool
	Transport                                                       string
	TreeFilterMode                                                  string
	CollapseChangelog                                               bool
	HideSkillCommands                                               bool
	ExtensionPackages                                               []packages.ExtensionPackage
	BranchSummary                                                   BranchSummarySettings
	SessionShareDestination                                         string
	Bedrock                                                         bedrock.Options
	FixedEndpoint                                                   bool
	ExternalEditor                                                  string
	HideThinkingBlock                                               bool
	HideImages                                                      bool
	ImageWidthCells                                                 int
	AutocompleteMaxVisible                                          int
	DoubleEscapeAction                                              string

	AgentDir         string
	ResourceDirs     []string
	Approve, Deny    bool
	Offline, Verbose bool
	Version, List    bool
	Query            string

	Provider, Model                 string
	API, BaseURL                    string
	Key                             string
	Token                           func(context.Context) (string, error)
	Headers                         map[string]string
	Registry                        Registry
	Patterns                        string
	Scope                           []catalog.Selection
	Thinking                        string
	ModelThinkingLevels             map[string]string
	ThinkingBudgets                 catalog.ThinkingBudgets
	ExplicitModel, ExplicitThinking bool
	ExplicitAccess                  bool
	scopedThinking                  bool
	radiusDiscovered                bool

	Mode, TUI                 string
	Print                     bool
	Prompt                    string
	Images                    []agent.Block
	System, Append            string
	NoContext                 bool
	Steering, FollowUp        string
	MaxTurns                  int
	Retry                     RetrySettings
	NoRetry                   bool
	AutoCompact               bool
	ContextWindow             int
	ReserveTokens, KeepTokens int
	limits                    TokenLimits
	overrides                 modelLimits

	Session, SessionID          string
	Dir, Name, Fork             string
	Export, Output              string
	Continue, Resume, NoSession bool

	Tools, Exclude                              string
	ToolAllowlist                               []string
	DisabledBuiltins                            map[string]bool
	NoTools, NoBuiltinTools                     bool
	ShellPath, ShellCommandPrefix               string
	MCP                                         string
	NoMCP, ExplicitMCP                          bool
	Extensions                                  []string
	Prompts, Skills                             string
	Theme                                       string
	ThemePaths, ThemeFiles                      []string
	NoExtensions, NoPrompts, NoSkills, NoThemes bool
}

func Parse(argv []string, stderr io.Writer) (Options, error) {
	return ParseWithTrust(argv, stderr, nil)
}

func ParseWithTrust(argv []string, stderr io.Writer, ask func(string) bool) (Options, error) {
	return ParseWithPolicy(argv, stderr, &TrustPolicy{Ask: ask})
}

// TrustPolicy runs user-scope handlers before consulting saved decisions and the terminal.
type TrustPolicy struct {
	Ask      func(string) bool
	Evaluate func(Options, string) (*bool, error)
}

func ParseWithPolicy(argv []string, stderr io.Writer, trust *TrustPolicy) (Options, error) {
	return ParseWithProviders(argv, stderr, trust, nil)
}

// ParseWithProviders runs registration after trust and settings resolution,
// before matching a provider, a model or the user's explicit scope.
func ParseWithProviders(
	argv []string,
	stderr io.Writer,
	trust *TrustPolicy,
	register func(*Options) error,
) (Options, error) {
	var o Options
	f := flag.NewFlagSet("pi", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() {
		_, _ = fmt.Fprintln(
			stderr,
			"Usage: pi [options] [@file ...] [prompt]\n       pi --desktop [--pi NAME | --dir PATH] (Windows)\n       pi env serve --token TOKEN\n       pi evals [options]\n       pi auth login|logout|check [provider]\n       pi install|list|remove|update [--local] [source]\n       pi update --release [--force]\nTrusted directories only. Default tools can run shell commands and modify files.",
		)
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
	f.Func(
		"theme",
		"load a theme file or directory (repeatable)",
		func(path string) error { o.ThemePaths = append(o.ThemePaths, path); return nil },
	)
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
	f.StringVar(&o.Export, "export", "", "export a session to HTML or branch JSONL and exit")
	f.StringVar(&o.Fork, "fork", "", "copy an existing session into a new branch")
	f.StringVar(&o.SessionID, "session-id", "", "open or create a session by exact ID")
	f.StringVar(&o.Name, "n", "", "alias for --name")
	f.StringVar(&o.Name, "name", "", "name this session")
	f.IntVar(&o.MaxTurns, "max-turns", 0, "optional agent turn limit (0 for unlimited)")
	f.IntVar(
		&o.ContextWindow,
		"context-window",
		0,
		"context window override (defaults to catalog, explicit 0 disables)",
	)
	f.StringVar(&o.Theme, "use-theme", "", "terminal theme name or light/dark pair")
	f.StringVar(&o.TUI, "tui-mode", "fullscreen", "fullscreen or regular interactive terminal")
	f.StringVar(
		&o.API,
		"api",
		os.Getenv("PI_API"),
		"openai-completions, openai-responses, azure-openai-responses, openai-codex-responses, google-interactions, google-generative-ai, google-vertex, pi-messages, mistral-conversations, bedrock-converse-stream or anthropic-messages",
	)
	f.StringVar(&o.Thinking, "thinking", "", "reasoning effort (defaults to medium on reasoning models)")
	f.StringVar(&o.Provider, "provider", os.Getenv("PI_PROVIDER"), "provider name")
	f.StringVar(&o.Patterns, "models", "", "comma-separated model scope with optional :thinking levels")
	f.StringVar(&o.Model, "model", os.Getenv("PI_MODEL"), "model ID or provider/model")
	f.StringVar(&o.BaseURL, "base-url", os.Getenv("PI_BASE_URL"), "custom API root (supply a key explicitly)")
	f.StringVar(&o.Key, "api-key", "", "API key (prefer provider environment variable)")
	f.StringVar(
		&o.System,
		"system-prompt",
		"",
		"system instructions",
	)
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
	f.StringVar(&o.MetricsFile, "metrics", "", "append task measurements as JSONL (requires --print)")
	f.StringVar(&o.TaskID, "task-id", "", "opaque benchmark task group for --metrics")
	f.StringVar(&o.ExpectedTools, "expected-tools", "", "expected comma-separated tool sequence for --metrics")
	f.StringVar(
		&o.VerifyCommand,
		"verify-command",
		"",
		"explicit post-task check using the enabled shell (requires --print)",
	)
	f.StringVar(
		&o.ComplexModel,
		"complex-model",
		"",
		"same-provider model for large prompt arguments (requires --print)",
	)
	f.BoolVar(
		&o.ResponseContinuation,
		"response-continuation",
		false,
		"allow stored OpenAI Responses and incremental history",
	)
	f.BoolVar(
		&o.ResumeStream,
		"resume-stream",
		false,
		"enable resumable background OpenAI Responses (requires storage)",
	)
	f.BoolVar(&o.PromptCaching, "prompt-caching", false, "enable provider cache hints for OpenAI or Anthropic")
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
	var explicitID bool
	f.Visit(func(v *flag.Flag) {
		if v.Name == "system-prompt" {
			o.System = promptSource(o.System, stderr)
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
	if (o.MetricsFile != "" || o.VerifyCommand != "" || o.ComplexModel != "") && (!o.Print || o.Mode == "rpc") {
		return o, errors.New("metrics, verification and complexity routing require --print in text or JSON mode")
	}
	if (o.TaskID != "" || o.ExpectedTools != "") && o.MetricsFile == "" {
		return o, errors.New("task-id and expected-tools require --metrics")
	}
	if o.ResumeStream && !o.ResponseContinuation {
		return o, errors.New("--resume-stream requires --response-continuation to allow provider storage")
	}
	o.ExplicitModel = o.Model != ""
	o.ExplicitMCP = o.MCP != ""
	if err := o.configure(f, trust); err != nil {
		return o, err
	}
	if o.TUI != "regular" && o.TUI != "fullscreen" {
		return o, fmt.Errorf("unknown tui mode %q", o.TUI)
	}
	if o.Mode != "text" && o.Mode != "json" && o.Mode != "rpc" {
		return o, fmt.Errorf("invalid mode %q", o.Mode)
	}

	registry, err := LoadRegistry(o.AgentDir)
	if err != nil {
		return o, err
	}
	o.Registry = registry
	if register != nil {
		if err := register(&o); err != nil {
			return o, err
		}
	}
	level, err := o.resolveRequested()
	if err != nil {
		return o, err
	}
	if !o.ExplicitThinking && level != "" {
		o.Thinking = level
		o.ExplicitThinking = true
	}
	if err := o.resolveScope(stderr); err != nil {
		return o, err
	}
	o.chooseInitialProvider()
	parts := f.Args()
	for i, s := range parts {
		if strings.HasPrefix(s, "@") && len(s) > 1 {
			b, err := os.ReadFile(s[1:])
			if err != nil {
				return o, err
			}
			mime := http.DetectContentType(b)
			if slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"}, mime) {
				block, note, err := o.ImagePolicy.Prepare(b, mime)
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
	if err := o.routeComplex(); err != nil {
		return o, err
	}
	p := providerPresets[o.Provider]
	o.ExplicitAccess = o.BaseURL != "" || o.Key != ""
	o.FixedEndpoint = o.BaseURL != "" || o.API != ""
	if o.Registry.IsVirtual(o.Provider, o.Model) && o.FixedEndpoint {
		return o, fmt.Errorf("virtual models cannot use a fixed API or endpoint")
	}
	if o.BaseURL == "" {
		endpoint, err := o.Registry.Resolve(o.Provider, o.Model, o.Key)
		if err != nil {
			return o, err
		}
		if o.Provider == "radius" && endpoint.Model == "" {
			return o, fmt.Errorf("no Radius chat model selected, run pi --list-models radius or specify --model")
		}
		o.Token = endpoint.Token
		o.Bedrock = endpoint.Bedrock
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
		if o.Provider == "azure" {
			if m, ok := catalog.Lookup(o.Provider, o.Model); ok {
				o.API = m.API
			}
		}
		if o.BaseURL != p.URL && o.Provider == "openai" {
			o.API = "openai-completions"
		}
	}
	if !slices.Contains(
		[]string{
			"openai-completions",
			"openai-responses",
			"azure-openai-responses",
			"google-generative-ai",
			"google-interactions",
			"openai-codex-responses",
			"google-vertex",
			"pi-messages",
			"mistral-conversations",
			"bedrock-converse-stream",
			"anthropic-messages",
			catalog.VirtualAPI,
		},
		o.API,
	) {
		return o, fmt.Errorf("unknown API %q", o.API)
	}
	if o.Provider == "openai" && o.Token != nil && o.API != "openai-responses" {
		return o, errors.New("ChatGPT sign-in requires the OpenAI Responses API")
	}
	if o.Provider == "google" && o.API == "openai-completions" && o.BaseURL == p.URL {
		o.BaseURL += "/openai"
	}
	if o.API == catalog.VirtualAPI && !o.Registry.IsVirtual(o.Provider, o.Model) {
		return o, fmt.Errorf("unknown virtual model %s/%s", o.Provider, o.Model)
	}
	if o.Provider == "anthropic" && o.API != "anthropic-messages" && o.API != catalog.VirtualAPI {
		return o, fmt.Errorf("anthropic requires anthropic-messages")
	}
	o.ReserveTokens, o.KeepTokens = o.CompactionTokens(o.Provider, o.Model)
	if !o.ExplicitThinking && !o.scopedThinking && level == "" {
		if value := o.ModelThinkingLevels[o.Provider+"/"+o.Model]; value != "" {
			o.Thinking = value
		}
	}
	if o.Thinking == "" && !o.ExplicitThinking {
		o.Thinking = "off"
		if m, ok := o.Registry.LookupChat(o.Provider, o.Model); ok {
			o.Thinking = catalog.ClampLevel(m.ThinkingLevels(), "medium")
		}
	}
	if !slices.Contains([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, o.Thinking) {
		return o, fmt.Errorf("invalid thinking level %q", o.Thinking)
	}
	if o.API == "anthropic-messages" || o.API == "mistral-conversations" {
		m, _ := o.Registry.LookupChat(o.Provider, o.Model)
		levels := m.ThinkingLevels()
		o.Thinking = catalog.ClampLevel(levels, o.Thinking)
	}
	return o, nil
}
