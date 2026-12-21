package tools

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

func read(a args) (string, error) {
	f, err := os.Open(a.Path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return ReadText(f, a.Offset, a.Limit)
}

// ReadText applies the agent's line and byte budgets to a text stream.
func ReadText(f io.Reader, offset, limit int) (string, error) {
	reader := bufio.NewReaderSize(f, maxBytes+2)
	start := max(1, offset)
	if limit == 0 || limit > 2000 {
		limit = 2000
	}
	var out strings.Builder
	for n := 1; ; n++ {
		line, err := reader.ReadSlice('\n')
		if n < start {
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = reader.ReadSlice('\n')
			}
			if errors.Is(err, io.EOF) {
				return "", fmt.Errorf("offset exceeds file length")
			}
			if err != nil {
				return "", err
			}
			continue
		}
		if errors.Is(err, io.EOF) && len(line) == 0 {
			if n == start && n > 1 {
				return "", fmt.Errorf("offset exceeds %d lines", n-1)
			}
			return out.String(), nil
		}
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
			return "", err
		}
		if n-start >= limit || out.Len()+len(line) > maxBytes {
			if n == start {
				return "", fmt.Errorf("line %d exceeds %d bytes", n, maxBytes)
			}
			return fmt.Sprintf("%s\n[continue at offset %d]", strings.TrimSuffix(out.String(), "\n"), n), nil
		}
		if !utf8.Valid(line) {
			return "", errors.New("expected UTF-8 text")
		}
		out.Write(line)
		if errors.Is(err, io.EOF) {
			return out.String(), nil
		}
	}
}
