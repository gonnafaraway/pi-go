package tools

import (
	"cmp"
	"encoding/json"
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
	result, err := applyEdits(data, a)
	if err != nil {
		return "", err
	}
	return save(a.Path, []byte(result))
}

// ApplyEdits performs the same unique-match checks on caller-supplied bytes.
func ApplyEdits(data []byte, raw []byte) (string, error) {
	var a args
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", err
	}
	return applyEdits(data, a)
}

func applyEdits(data []byte, a args) (string, error) {
	if !utf8.Valid(data) {
		return "", errors.New("expected UTF-8 text")
	}
	if len(a.Edits) == 0 {
		a.Edits = []change{a.change}
	}
	original := string(data)
	spans, err := locate(original, a.Edits)
	if err != nil {
		return "", err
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
	return result, nil
}

func save(path string, data []byte) (string, error) {
	mode := os.FileMode(0o600)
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
