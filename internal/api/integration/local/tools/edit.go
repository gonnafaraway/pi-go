package tools

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

type change struct {
	OldText string
	NewText *string
}
type span struct {
	start, end int
	value      string
}

func edit(a args) (string, error) {
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errors.New("expected UTF-8 text")
	}
	if len(a.Edits) == 0 {
		a.Edits = []change{a.change}
	}
	normalize := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	original := normalize(string(data))
	var spans []span
	for _, e := range a.Edits {
		old := normalize(e.OldText)
		i := strings.Index(original, old)
		if old == "" || e.NewText == nil || i < 0 || strings.LastIndex(original, old) != i {
			return "", errors.New("each edit needs a unique nonempty oldText and a newText")
		}
		spans = append(spans, span{i, i + len(old), normalize(*e.NewText)})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var next strings.Builder
	pos := 0
	for _, s := range spans {
		if s.start < pos {
			return "", errors.New("overlapping edits")
		}
		next.WriteString(original[pos:s.start])
		next.WriteString(s.value)
		pos = s.end
	}
	next.WriteString(original[pos:])
	result := next.String()
	if original == result {
		return "", errors.New("no changes")
	}
	if bytes.Contains(data, []byte("\r\n")) {
		result = strings.ReplaceAll(result, "\n", "\r\n")
	}
	return save(a.Path, []byte(result))
}

func save(path string, data []byte) (string, error) {
	mode := os.FileMode(0600)
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return "", errors.New("destination must be a regular file")
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pi-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return "", err
	}
	return fmt.Sprintf("Wrote %d bytes to %s", len(data), path), nil
}
