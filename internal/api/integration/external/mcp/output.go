package mcp

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

const outputLimit = 20 << 10

type outputSaver func(data []byte, extension string) (string, error)

func saveOutput(data []byte, extension string) (string, error) {
	file, err := os.CreateTemp("", "pi-mcp-*"+extension)
	if err != nil {
		return "", err
	}
	_, err = file.Write(data)
	if err := errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

var resourceExtension = regexp.MustCompile(`\.[a-zA-Z0-9]{1,8}$`)

func extensionOf(uri string) string {
	if u, err := url.Parse(uri); err == nil && u.IsAbs() && u.Opaque == "" {
		uri = u.EscapedPath()
	}
	if ext := resourceExtension.FindString(uri); ext != "" {
		return ext
	}
	return ".bin"
}

func formatSize(size int64) string {
	switch {
	case size < 1024:
		return fmt.Sprintf("%dB", size)
	case size < 1<<20:
		return fmt.Sprintf("%.1fKB", float64(size)/1024)
	default:
		return fmt.Sprintf("%.1fMB", float64(size)/(1<<20))
	}
}

func resourceLink(server string, p part) string {
	title := stringOr(p.Title, p.Name)
	var details []string
	if mime := stringOr(p.MIMEType, ""); mime != "" {
		details = append(details, mime)
	}
	if p.Size != nil {
		details = append(details, formatSize(*p.Size))
	}
	label := fmt.Sprintf(`[Resource %s "%s"`, p.URI, title)
	if len(details) != 0 {
		label += " (" + strings.Join(details, ", ") + ")"
	}
	if p.Description != "" {
		label += ": " + p.Description
	}
	return label + `. Read it with read_mcp_resource (server "` + server + `")]`
}

func resourceText(p part, data []byte, save outputSaver) string {
	mime := stringOr(p.MIMEType, "unknown type")
	kind, _, _ := strings.Cut(mime, ";")
	kind = strings.ToLower(strings.TrimSpace(kind))
	if strings.HasPrefix(kind, "text/") || kind == "application/json" || strings.HasSuffix(kind, "+json") ||
		strings.HasSuffix(kind, "+xml") {
		return strings.ToValidUTF8(string(data), "�")
	}
	label := fmt.Sprintf("[Binary resource %s (%s, %s)", p.URI, mime, formatSize(int64(len(data))))
	path, err := save(data, extensionOf(p.URI))
	if err != nil {
		return label + " could not be saved: " + err.Error() + "]"
	}
	return label + " saved to " + path + "]"
}

// Count bytes for the budget and code points for the omission marker. Images
// retain their order and never count against the text budget.
func limitOutput(blocks []agent.Block, save outputSaver) []agent.Block {
	var text []string
	for _, b := range blocks {
		if b.Type == "text" {
			text = append(text, b.Text)
		}
	}
	full := strings.Join(text, "\n")
	if len(full) <= outputLimit {
		return blocks
	}
	head, tail := outputLimit/2, len(full)-outputLimit/2
	for head > 0 && !utf8.RuneStart(full[head]) {
		head--
	}
	for tail < len(full) && !utf8.RuneStart(full[tail]) {
		tail++
	}
	lines := strings.Count(full, "\n")
	if !strings.HasSuffix(full, "\n") {
		lines++
	}
	summary := fmt.Sprintf(
		"Warning: truncated output (original token count: %d)\nTotal output lines: %d\n\n%s…%d chars truncated…%s",
		(len(full)+3)/4,
		lines,
		full[:head],
		utf8.RuneCountInString(full[head:tail]),
		full[tail:],
	)
	path, err := save([]byte(full), ".txt")
	if err != nil {
		summary += "\n\n[Could not save the full output: " + err.Error() + "]"
	} else {
		summary += "\n\n[Full output: " + path + " (read it with offset/limit)]"
	}
	result := agent.Text(summary)
	for _, b := range blocks {
		if b.Type == "image" {
			result = append(result, b)
		}
	}
	return result
}
