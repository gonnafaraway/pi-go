package env

import (
	"encoding/json"
	"os"
	"strings"
)

// DisplayOptions contains the resolved screen settings. Zero wheel lines and
// nil hyperlinks defer to the terminal. An empty code indent is meaningful.
type DisplayOptions struct {
	EditorPadding  int
	OutputPadding  int
	WheelLines     int
	HardwareCursor bool
	Hyperlinks     *bool
	CodeIndent     string
	ShowLinkURLs   bool
}

func (cfg settings) display() DisplayOptions {
	d := DisplayOptions{
		EditorPadding:  max(0, min(3, cfg.EditorPaddingX)),
		OutputPadding:  1,
		HardwareCursor: os.Getenv("PI_HARDWARE_CURSOR") == "1",
		CodeIndent:     "  ",
		ShowLinkURLs:   cfg.Markdown.ShowLinkURLs,
	}
	if cfg.OutputPad != nil && *cfg.OutputPad == 0 {
		d.OutputPadding = 0
	}
	if cfg.ShowHardwareCursor != nil {
		d.HardwareCursor = *cfg.ShowHardwareCursor
	}
	if cfg.Markdown.CodeBlockIndent != nil {
		d.CodeIndent = strings.Map(func(r rune) rune {
			if r < ' ' && r != '\t' || r >= 127 && r <= 159 {
				return -1
			}
			return r
		}, *cfg.Markdown.CodeBlockIndent)
	}
	var lines float64
	if raw := cfg.FullscreenWheelScrollLines; len(raw) > 0 && string(raw) != "null" &&
		json.Unmarshal(raw, &lines) == nil {
		d.WheelLines = int(max(1, min(100, lines)))
	}
	switch string(cfg.Terminal.Hyperlinks) {
	case "true", "false":
		on := string(cfg.Terminal.Hyperlinks) == "true"
		d.Hyperlinks = &on
	}
	return d
}
