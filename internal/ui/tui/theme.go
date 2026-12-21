package tui

import (
	"embed"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/gonnafaraway/pi-go/internal/config"
)

//go:embed dark.json light.json
var builtins embed.FS

func themeDir(o config.Options) string {
	if o.NoThemes {
		return ""
	}
	return o.AgentDir
}

func terminalDark() bool {
	parts := strings.Split(os.Getenv("COLORFGBG"), ";")
	bg, err := strconv.Atoi(parts[len(parts)-1])
	return err != nil || bg < 7 || bg == 8
}

func (s *screen) syncThemeFiles() {
	if s.themeFiles == nil {
		return
	}
	files := s.themeFiles()
	if !s.pendingTheme && slices.Equal(files, s.options.ThemeFiles) {
		return
	}
	s.pendingTheme = false
	s.options.ThemeFiles = files
	colors, err := loadPalette(themeDir(s.options), s.options.Theme, s.dark, files...)
	if err != nil {
		s.status = safe(err.Error())
		return
	}
	if !maps.Equal(colors, s.colors) {
		s.paletteChanged = true
		s.applyPalette(colors)
	}
	s.monitorTheme()
}

func (s *screen) changeTheme(selection string) {
	colors, err := loadPalette(themeDir(s.options), selection, s.dark, s.options.ThemeFiles...)
	if err != nil {
		s.status = safe(err.Error())
		return
	}
	s.options.Theme = selection
	s.applyPalette(colors)
	s.monitorTheme()
	if s.cancel == nil && s.hookCancel == nil {
		s.restore()
	}
}

func (s *screen) applyPalette(colors palette) {
	s.colors = colors
	if s.stream.preview != "" {
		s.stream.blocks = nil
		s.renderWrites(s.stream.files)
		s.appendReply("")
		s.refresh(s.view.AtBottom())
	}
}

type palette map[string]string

func (p palette) style(role string) lipgloss.Style {
	style := lipgloss.NewStyle()
	if v := p[role]; v != "" {
		return style.Foreground(lipgloss.Color(v))
	}
	return style
}

type themeFile struct {
	Schema               string `json:"$schema"`
	Name                 string
	Appearance           string
	Vars, Colors, Export map[string]any
}

var (
	colorNumber = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?$`)
	colorHex    = regexp.MustCompile(`^#(?:[\da-fA-F]{3}|[\da-fA-F]{6})$`)
)

func colorValue(value any, vars map[string]any) (string, error) {
	for depth := 0; depth <= len(vars); depth++ {
		if v, ok := value.(float64); ok && v >= 0 && v <= 255 && v == math.Trunc(v) {
			return strconv.Itoa(int(v)), nil
		}
		str, ok := value.(string)
		if !ok {
			break
		}
		if str == "" || colorHex.MatchString(str) {
			return str, nil
		}
		if next, found := vars[str]; found {
			value = next
			continue
		}
		str = strings.ToLower(str)
		if !strings.HasSuffix(str, ")") {
			break
		}
		hsl := strings.HasPrefix(str, "okhsl(")
		if !hsl && !strings.HasPrefix(str, "oklch(") {
			break
		}
		fields := strings.Fields(str[6 : len(str)-1])
		if len(fields) != 3 {
			break
		}
		if !hsl {
			fields[0], fields[2] = fields[2], fields[0]
		}
		var numbers [3]float64
		for i, f := range fields {
			if i == 0 {
				f = strings.TrimSuffix(f, "deg")
			}
			raw, pct := strings.CutSuffix(f, "%")
			if pct && (i == 0 || (!hsl && i == 1)) {
				return "", fmt.Errorf("invalid percentage %q", f)
			}
			if !colorNumber.MatchString(raw) {
				return "", fmt.Errorf("invalid channel %q", f)
			}
			n, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return "", fmt.Errorf("invalid channel %q", f)
			}
			if pct {
				n /= 100
			}
			numbers[i] = n
		}
		h, s, l := numbers[0], numbers[1], numbers[2]
		if l < 0 || l > 1 || s < 0 || hsl && s > 1 {
			break
		}
		return perceptual(math.Mod(math.Mod(h, 360)+360, 360), s, l, hsl), nil
	}
	return "", fmt.Errorf("invalid color or cyclic reference %v", value)
}

func loadPalette(dir, selection string, dark bool, files ...string) (palette, error) {
	name, alt, pair := strings.Cut(selection, "/")
	if pair && dark {
		name = alt
	}
	if name == "" || name == "system" {
		return palette{
			"accent":          "5",
			"userMessageText": "6",
			"borderMuted":     "8",
			"success":         "2",
			"error":           "1",
			"muted":           "8",
			"mdHeading":       "3",
			"mdCode":          "5",
			"mdCodeBlock":     "2",
			"mdQuote":         "8",
		}, nil
	}
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:") {
		return nil, fmt.Errorf("invalid theme name %q", name)
	}
	if name == "dark" || name == "light" {
		data, err := builtins.ReadFile(name + ".json")
		if err != nil {
			return nil, err
		}
		return parsePalette(name, data)
	}
	path := themePath(dir, name, files)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parsePalette(name, data)
}

func themePath(dir, name string, files []string) string {
	for i := len(files) - 1; i >= 0; i-- {
		if declaredThemeName(files[i]) == name {
			return files[i]
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "themes", name+".json")
}
