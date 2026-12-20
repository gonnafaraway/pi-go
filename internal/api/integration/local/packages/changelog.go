package packages

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/repository/preferences"
)

// ExtensionPackage records the configured source, independent of its cache path.
type ExtensionPackage struct {
	Root, Source, Scope string
}

type ExtensionUpdate struct {
	Name, Version, Markdown string
}

type releaseNotes struct {
	key     string
	name    string
	version string
	text    string
}

func (p ExtensionPackage) key() string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		Source string `json:"source"`
		Scope  string `json:"scope"`
	}{p.Source, p.Scope})
	return strings.TrimSpace(b.String())
}

// ExtensionUpdates remembers a fresh install silently. Reading the package
// outside the settings lock keeps unrelated profile updates responsive.
func ExtensionUpdates(ctx context.Context, dir string, entries []ExtensionPackage) ([]ExtensionUpdate, error) {
	var notes []releaseNotes
	seen := map[string]bool{}
	for _, p := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := p.key()
		if seen[key] {
			continue
		}
		if note, ok := p.notes(); ok {
			seen[key] = true
			note.key = key
			notes = append(notes, note)
		}
	}
	if len(notes) == 0 {
		return nil, nil
	}
	var updates []ExtensionUpdate
	err := preferences.EditStringMap(ctx, dir, "extensionChangelogVersions", func(versions map[string]string) bool {
		changed := false
		for _, n := range notes {
			previous := versions[n.key]
			if previous == n.version {
				continue
			}
			if last, ok := parseRelease(previous); ok {
				markdown := newerEntries(n.text, n.name, last)
				if markdown == "" {
					continue
				}
				updates = append(updates, ExtensionUpdate{Name: n.name, Version: n.version, Markdown: markdown})
			}
			versions[n.key] = n.version
			changed = true
		}
		return changed
	})
	if err != nil {
		return nil, err
	}
	return updates, nil
}

func (p ExtensionPackage) notes() (releaseNotes, bool) {
	var info struct {
		Name, Version string
		Pi            struct{ ChangelogPath *string }
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return releaseNotes{}, false
	}
	defer func() { _ = root.Close() }()
	data, ok := readMetadata(root, "package.json")
	if !ok || json.Unmarshal(data, &info) != nil || info.Version == "" {
		return releaseNotes{}, false
	}
	path := "CHANGELOG.md"
	if info.Pi.ChangelogPath != nil {
		path = *info.Pi.ChangelogPath
	}
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(p.Root, path)
		if err != nil {
			return releaseNotes{}, false
		}
	}
	text, ok := readMetadata(root, path)
	if !ok {
		return releaseNotes{}, false
	}
	if info.Name == "" {
		info.Name = p.Source
	}
	return releaseNotes{name: info.Name, version: info.Version, text: string(text)}, true
}

func readMetadata(root *os.Root, path string) ([]byte, bool) {
	const limit = 1 << 20
	if !filepath.IsLocal(path) {
		return nil, false
	}
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, false
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit {
		return nil, false
	}
	return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), true
}

var releasePattern = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)`)

// Pi compares only the leading three numbers, including for prereleases.
func parseRelease(input string) ([3]uint64, bool) {
	var v [3]uint64
	match := releasePattern.FindStringSubmatch(strings.TrimPrefix(strings.TrimSpace(input), "v"))
	if match == nil {
		return v, false
	}
	for i, part := range match[1:] {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func newerEntries(text, name string, last [3]uint64) string {
	var entries []string
	var section strings.Builder
	flush := func() {
		if section.Len() != 0 {
			entries = append(entries, strings.TrimSpace(section.String()))
			section.Reset()
		}
	}
	for line := range strings.Lines(strings.ReplaceAll(text, "\r\n", "\n")) {
		if strings.HasPrefix(line, "## ") {
			flush()
			title := strings.TrimLeft(line[3:], " \t")
			heading := strings.TrimPrefix(title, "[")
			v, ok := parseRelease(heading)
			if ok && !strings.HasPrefix(heading, "v") && slices.Compare(v[:], last[:]) > 0 {
				section.WriteString("## " + name + " " + title)
			}
		} else if section.Len() != 0 {
			section.WriteString(line)
		}
	}
	flush()
	return strings.Join(entries, "\n\n")
}
