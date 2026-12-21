package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/service/attachment"
)

type BranchSummarySettings struct {
	ReserveTokens int  `json:"reserveTokens"`
	SkipPrompt    bool `json:"skipPrompt"`
}

type settings struct {
	EnableSkillCommands        *bool
	ThinkingBudgets            map[string]int
	HTTPIdleTimeoutMS          json.RawMessage
	WebSocketConnectTimeoutMS  json.RawMessage
	EditorPaddingX             int
	OutputPad                  *int
	FullscreenWheelScrollLines json.RawMessage
	FullscreenScrollbar        string
	FullscreenExitOutput       string
	FullscreenCopyOnSelect     *bool
	ShowHardwareCursor         *bool
	Markdown                   struct {
		CodeBlockIndent *string
		ShowLinkURLs    bool
	}
	Images struct {
		AutoResize  *bool
		BlockImages bool
	}
	Transport               string
	Websockets              *bool
	TreeFilterMode          string
	BranchSummary           BranchSummarySettings
	SessionShareDestination string
	ExternalEditor          string
	HideThinkingBlock       bool
	CollapseChangelog       bool
	Terminal                struct {
		ShowTerminalProgress bool
		Hyperlinks           json.RawMessage
		ShowImages           *bool
		ImageWidthCells      int
	}
	AutocompleteMaxVisible int
	DoubleEscapeAction     string

	ShellPath, ShellCommandPrefix string
	Compaction                    struct {
		Enabled *bool
		TokenLimits
		ModelOverrides modelLimits
	}
	ModelThinkingLevels                                 map[string]string
	Theme                                               string
	EnabledModels                                       []string
	DefaultProvider, DefaultModel, DefaultThinkingLevel string
	DefaultTools                                        []string
	DefaultProjectTrust, SessionDir, TUIMode            string
	SteeringMode, FollowUpMode                          string
	Retry                                               RetrySettings
}

func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func ancestors(path string) []string {
	var result []string
	for {
		result = append(result, path)
		parent := filepath.Dir(path)
		if parent == path {
			return result
		}
		path = parent
	}
}

func (o Options) trusted(policy string, trust *TrustPolicy) (bool, error) {
	if o.Approve && o.Deny {
		return false, errors.New("conflicting project trust flags")
	}
	if o.Approve || o.Deny {
		return o.Approve, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return false, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return false, err
	}
	requiresTrust := trust != nil && hasProjectResources(cwd)
	if requiresTrust && trust.Evaluate != nil {
		decision, err := trust.Evaluate(o, cwd)
		if err != nil {
			return false, err
		}
		if decision != nil {
			return *decision, nil
		}
	}
	decisions, err := loadTrust(filepath.Join(o.AgentDir, "trust.json"))
	if err != nil {
		return false, err
	}
	if _, decision := nearest(decisions, cwd); decision != nil {
		return *decision, nil
	}
	if policy == "always" {
		return true, nil
	}
	if !requiresTrust || policy == "never" || trust.Ask == nil || o.Mode != "text" || o.Print {
		return false, nil
	}
	return trust.Ask(cwd), nil
}

func hasProjectResources(cwd string) bool {
	for _, name := range []string{"settings.json", "mcp.json", "extensions", "themes", "prompts", "skills", "SYSTEM.md", "APPEND_SYSTEM.md"} {
		if _, err := os.Stat(filepath.Join(cwd, ".pi", name)); err == nil {
			return true
		}
	}
	return false
}

// ProjectTrusted checks saved trust without showing an interactive prompt.
func ProjectTrusted(dir string) (bool, error) {
	var cfg settings
	if err := readJSON(filepath.Join(dir, "settings.json"), &cfg); err != nil {
		return false, err
	}
	return (Options{AgentDir: dir}).trusted(cfg.DefaultProjectTrust, nil)
}

func toolList(items []string) string {
	var tools []string
	if !slices.ContainsFunc(
		items,
		func(s string) bool { return !strings.HasPrefix(s, "+") && !strings.HasPrefix(s, "-") },
	) &&
		len(items) > 0 {
		tools = []string{"read", "bash", "edit", "write"}
	}
	for _, v := range items {
		if strings.HasPrefix(v, "-") {
			tools = slices.DeleteFunc(tools, func(t string) bool { return t == v[1:] })
			continue
		}
		name := strings.TrimPrefix(v, "+")
		if name != "" && !slices.Contains(tools, name) {
			tools = append(tools, name)
		}
	}
	return strings.Join(tools, ",")
}

func (o *Options) configure(f *flag.FlagSet, trust *TrustPolicy) error {
	if o.AgentDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		o.AgentDir = filepath.Join(home, ".pi", "agent")
	}
	cfg := settings{Retry: defaultRetry(), BranchSummary: BranchSummarySettings{ReserveTokens: 16384}}
	if err := readJSON(filepath.Join(o.AgentDir, "settings.json"), &cfg); err != nil {
		return err
	}
	approved, err := o.trusted(cfg.DefaultProjectTrust, trust)
	if err != nil {
		return err
	}
	dirs := []string{o.AgentDir}
	inherited := slices.Clone(cfg.DefaultTools)
	if approved {
		dirs = append(dirs, ".pi")
		cfg.DefaultTools = nil
		if err = readJSON(filepath.Join(".pi", "settings.json"), &cfg); err != nil {
			return err
		}
	}
	if cfg.DefaultTools == nil {
		cfg.DefaultTools = inherited
	} else if len(cfg.DefaultTools) > 0 && onlyModifiers(cfg.DefaultTools) && inherited != nil {
		cfg.DefaultTools = modifiedTools(toolList(inherited), cfg.DefaultTools)
	}
	if cfg.BranchSummary.ReserveTokens < 0 {
		return errors.New("branchSummary.reserveTokens cannot be negative")
	}
	o.BranchSummary = cfg.BranchSummary
	o.TreeFilterMode = cfg.TreeFilterMode
	switch cfg.Transport {
	case "auto", "websocket", "websocket-cached", "sse":
		o.Transport = cfg.Transport
	case "":
		o.Transport = "auto"
		if cfg.Websockets != nil {
			if *cfg.Websockets {
				o.Transport = "websocket"
			} else {
				o.Transport = "sse"
			}
		}
	default:
		return errors.New("transport must be auto, websocket, websocket-cached or sse")
	}
	o.HTTPIdleTimeout, err = timeoutSetting("httpIdleTimeoutMs", cfg.HTTPIdleTimeoutMS, 5*time.Minute)
	if err != nil {
		return err
	}
	if len(cfg.WebSocketConnectTimeoutMS) > 0 {
		timeout, err := timeoutSetting("websocketConnectTimeoutMs", cfg.WebSocketConnectTimeoutMS, 0)
		if err != nil {
			return err
		}
		o.WebSocketConnectTimeout = &timeout
	}
	o.ResourceDirs = dirs
	o.ExternalEditor = cfg.ExternalEditor
	switch cfg.SessionShareDestination {
	case "radius", "gist":
		o.SessionShareDestination = cfg.SessionShareDestination
	default:
		o.SessionShareDestination = "auto"
	}
	o.HideThinkingBlock = cfg.HideThinkingBlock
	o.CollapseChangelog = cfg.CollapseChangelog
	o.HideSkillCommands = cfg.EnableSkillCommands != nil && !*cfg.EnableSkillCommands
	o.Display = cfg.display()
	o.BlockImages = cfg.Images.BlockImages
	o.ImagePolicy = new(attachment.Policy)
	if cfg.Images.AutoResize != nil {
		o.ImagePolicy.SetAutoResize(*cfg.Images.AutoResize)
	}
	o.HideImages = cfg.Terminal.ShowImages != nil && !*cfg.Terminal.ShowImages
	o.ImageWidthCells = cfg.Terminal.ImageWidthCells
	o.AutocompleteMaxVisible = cfg.AutocompleteMaxVisible
	if o.AutocompleteMaxVisible <= 0 {
		o.AutocompleteMaxVisible = 5
	}
	o.DoubleEscapeAction = cfg.DoubleEscapeAction
	if o.DoubleEscapeAction == "" {
		o.DoubleEscapeAction = "tree"
	}
	if !slices.Contains([]string{"tree", "fork", "none"}, o.DoubleEscapeAction) {
		return fmt.Errorf("invalid doubleEscapeAction %q", o.DoubleEscapeAction)
	}
	o.ShellPath, o.ShellCommandPrefix = cfg.ShellPath, cfg.ShellCommandPrefix
	flags := map[string]bool{}
	f.Visit(func(v *flag.Flag) { flags[v.Name] = true })
	if o.Provider == "" && !strings.Contains(o.Model, "/") {
		o.Provider = cfg.DefaultProvider
	}
	if o.Model == "" && (o.Provider == cfg.DefaultProvider || o.Provider == "") {
		o.Model = cfg.DefaultModel
	}
	o.ExplicitThinking = flags["thinking"]
	if !flags["models"] {
		o.Patterns = strings.Join(cfg.EnabledModels, ",")
	}
	if !flags["thinking"] && cfg.DefaultThinkingLevel != "" {
		o.Thinking = cfg.DefaultThinkingLevel
	}
	o.AutoCompact = cfg.Compaction.Enabled == nil || *cfg.Compaction.Enabled
	if flags["context-window"] {
		o.AutoCompact = o.ContextWindow > 0
	}
	o.ModelThinkingLevels = cfg.ModelThinkingLevels
	for level, budget := range cfg.ThinkingBudgets {
		switch level {
		case "minimal", "low", "medium", "high":
			if int64(budget) > 1<<53-1 || budget < -1 {
				return fmt.Errorf("invalid thinking budget for %q", level)
			}
		default:
			return fmt.Errorf("invalid thinking budget level %q", level)
		}
	}
	o.ThinkingBudgets = cfg.ThinkingBudgets
	o.limits = cfg.Compaction.TokenLimits
	o.overrides = cfg.Compaction.ModelOverrides
	for name, limits := range o.overrides {
		if !limits.valid() {
			return fmt.Errorf("invalid compaction settings for %q", name)
		}
	}
	if o.ContextWindow < 0 || !o.limits.valid() {
		return errors.New("compaction token limits cannot be negative")
	}
	if !flags["use-theme"] {
		o.Theme = cfg.Theme
	}
	if !flags["tui-mode"] && cfg.TUIMode != "" {
		o.TUI = cfg.TUIMode
	}
	if err := o.configureTools(cfg.DefaultTools, flags["tools"] || flags["t"]); err != nil {
		return err
	}
	if o.Dir == "" {
		o.Dir = cfg.SessionDir
	}
	o.Steering, o.FollowUp = cfg.SteeringMode, cfg.FollowUpMode
	for _, mode := range []string{o.Steering, o.FollowUp} {
		if mode != "" && mode != "one-at-a-time" && mode != "all" {
			return fmt.Errorf("invalid queue mode %q", mode)
		}
	}
	if !cfg.Retry.valid() {
		return errors.New("invalid retry settings")
	}
	o.Retry = cfg.Retry
	o.NoRetry = cfg.Retry.Enabled != nil && !*cfg.Retry.Enabled
	var prompts, skills, servers []string
	extra := ""
	for _, dir := range dirs {
		if !o.NoPrompts {
			prompts = append(prompts, filepath.Join(dir, "prompts"))
		}
		if !o.NoSkills {
			skills = append(skills, filepath.Join(dir, "skills"))
		}
		if !o.NoMCP && !o.NoTools && o.MCP == "" {
			file := filepath.Join(dir, "mcp.json")
			if _, err := os.Stat(file); err == nil {
				servers = append(servers, file)
			}
		}
		for _, name := range []string{"SYSTEM.md", "APPEND_SYSTEM.md"} {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if name == "SYSTEM.md" {
				if !flags["system-prompt"] {
					o.System = string(b)
				}
			} else {
				extra = string(b)
			}
		}
	}
	if extra != "" && !flags["append-system-prompt"] {
		o.Append = extra + "\n" + o.Append
	}
	sep := string(os.PathListSeparator)
	if o.Skills != "" {
		skills = append(skills, o.Skills)
	}
	if o.Prompts != "" {
		prompts = append(prompts, o.Prompts)
	}
	o.Skills = strings.Join(skills, sep)
	o.Prompts = strings.Join(prompts, sep)
	if o.MCP == "" {
		o.MCP = strings.Join(servers, sep)
	}
	return nil
}

func ContextFiles(agentDir, cwd string) (string, error) {
	dirs := ancestors(cwd)
	slices.Reverse(dirs)
	var result strings.Builder
	seen := map[string]bool{}
	for _, dir := range append([]string{agentDir}, dirs...) {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		for _, name := range []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"} {
			file := filepath.Join(dir, name)
			data, err := os.ReadFile(file)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			_, _ = fmt.Fprintf(&result, "\nInstructions from %s:\n%s\n", file, data)
			break
		}
	}
	return result.String(), nil
}
