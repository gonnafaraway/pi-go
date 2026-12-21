package tui

import (
	"net/url"
	"os"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

func terminalLinks(override *bool) bool {
	if override != nil {
		return *override
	}
	switch os.Getenv("PI_HYPERLINKS") {
	case "1":
		return true
	case "0":
		return false
	}
	term := strings.ToLower(os.Getenv("TERM"))
	if os.Getenv("TMUX") != "" || strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen") {
		return false
	}
	switch strings.ToLower(os.Getenv("TERM_PROGRAM")) {
	case "herdr", "rex", "kitty", "ghostty", "wezterm", "warpterminal", "iterm.app", "alacritty", "vscode", "zed":
		return true
	case "orca":
		return os.Getenv("ORCA_IMAGE_PROTOCOL") == "kitty"
	}
	for _, key := range []string{"KITTY_WINDOW_ID", "GHOSTTY_RESOURCES_DIR", "WEZTERM_PANE", "WARP_SESSION_ID", "WARP_TERMINAL_SESSION_UUID", "ITERM_SESSION_ID", "ALACRITTY_WINDOW_ID"} {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return strings.Contains(term, "ghostty") || strings.Contains(term, "alacritty")
}

// Reject terminal control characters and arbitrary URI schemes before
// wrapping the displayed label in an OSC 8 sequence.
func linkTarget(target string) bool {
	if len(target) > 4096 || strings.IndexFunc(target, unicode.IsControl) >= 0 {
		return false
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	case "file":
		return u.Path != ""
	}
	return false
}

func (r markdownRenderer) link(label, target string) string {
	plain := ansi.Strip(label)
	clickable := r.links && linkTarget(target)
	if clickable {
		label = ansi.SetHyperlink(target) + label + ansi.ResetHyperlink()
	}
	if (!clickable || r.showLinkURLs) && target != plain && target != "mailto:"+plain {
		label += r.style("mdLinkUrl").Render(" (" + target + ")")
	}
	return label
}
