package tui

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Query the file URL flavor only. Finder can also put a preview image or
// text on the pasteboard. Keeping URLs encoded preserves embedded newlines
// until the entire selection can be checked.
const finderScript = `ObjC.import('AppKit')
function run() {
  var items = $.NSPasteboard.generalPasteboard.pasteboardItems
  var urls = []
  for (var i = 0; i < items.count; i++) {
    var value = ObjC.unwrap(items.objectAtIndex(i).stringForType('public.file-url'))
    if (value) urls.push(value)
  }
  return JSON.stringify(urls)
}`

func clipboardFiles(parent context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", finderScript)
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, nil
	}
	return fileURLs(data)
}

func fileURLs(data []byte) ([]string, error) {
	var paths []string
	if err := json.Unmarshal(data, &paths); err != nil {
		return nil, err
	}
	for i, raw := range paths {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "file" || u.User != nil || (u.Host != "" && u.Host != "localhost") ||
			!strings.HasPrefix(u.Path, "/") || !utf8.ValidString(u.Path) || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("invalid clipboard file URL")
		}
		if strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
			return nil, errors.New("clipboard file path contains control characters")
		}
		paths[i] = u.Path
	}
	return paths, nil
}

var plainShellPath = regexp.MustCompile(`^[a-zA-Z0-9_./~:@-]+$`)

func pathsAtCursor(draft editSnapshot, paths []string) string {
	separator := "\n"
	if strings.HasPrefix(strings.TrimSpace(draft.text), "!") {
		separator = " "
		quoted := make([]string, len(paths))
		for i, path := range paths {
			quoted[i] = path
			if !plainShellPath.MatchString(path) {
				quoted[i] = "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
			}
		}
		paths = quoted
	}
	line := []rune(strings.Split(draft.text, "\n")[draft.line])
	col := min(draft.col, len(line))
	text := strings.Join(paths, separator)
	if col > 0 && !unicode.IsSpace(line[col-1]) {
		text = " " + text
	}
	if col < len(line) && !unicode.IsSpace(line[col]) {
		text += " "
	}
	return text
}
