package tools

import (
	"errors"
	"strings"

	"golang.org/x/text/unicode/norm"
)

func punctuation(r rune) rune {
	switch {
	case r >= '‘' && r <= '‛':
		return '\''
	case r >= '“' && r <= '‟':
		return '"'
	case r >= '‐' && r <= '―' || r == '−':
		return '-'
	case r == '\u00a0' || r >= '\u2002' && r <= '\u200a' || r == '\u202f' || r == '\u205f' || r == '\u3000':
		return ' '
	}
	return r
}

// project maps normalized UTF-8 byte boundaries back to the original file.
// Only the replacement spans are rewritten, even for mixed newline styles.
func project(src string, fuzzy bool) (string, []int) {
	if !fuzzy && !strings.Contains(src, "\r") {
		return src, nil
	}
	buf := make([]byte, 0, len(src))
	offsets := make([]int, 1, len(src)+1)
	var it norm.Iter
	if fuzzy {
		it.InitString(norm.NFKC, src)
	}
	for pos := 0; pos < len(src); {
		var part string
		if src[pos] == '\r' || src[pos] == '\n' {
			if fuzzy {
				for len(buf) > 0 && (buf[len(buf)-1] == ' ' || buf[len(buf)-1] == '\t') {
					buf = buf[:len(buf)-1]
					offsets = offsets[:len(offsets)-1]
				}
			}
			if strings.HasPrefix(src[pos:], "\r\n") {
				pos++
			}
			pos++
			part = "\n"
			if fuzzy {
				_, _ = it.Seek(int64(pos), 0)
			}
		} else if fuzzy {
			part = strings.Map(punctuation, string(it.Next()))
			pos = it.Pos()
		} else {
			part = src[pos : pos+1]
			pos++
		}
		buf = append(buf, part...)
		for range len(part) {
			offsets = append(offsets, pos)
		}
	}
	if fuzzy {
		for len(buf) > 0 && (buf[len(buf)-1] == ' ' || buf[len(buf)-1] == '\t') {
			buf = buf[:len(buf)-1]
			offsets = offsets[:len(offsets)-1]
		}
	}
	return string(buf), offsets
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func lineEnding(src string, at int) string {
	i := strings.IndexByte(src[at:], '\n')
	if i >= 0 {
		i += at
	} else {
		i = strings.LastIndexByte(src[:at], '\n')
	}
	if i < 0 && strings.Contains(src, "\r") {
		return "\r"
	}
	if i > 0 && src[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

func locate(src string, changes []change) ([]span, error) {
	var spans []span
	exact, positions := project(src, false)
	var fuzzy string
	var mapping []int
	for _, e := range changes {
		if e.OldText == "" || e.NewText == nil {
			return nil, errors.New("each edit needs oldText and newText")
		}
		needle := normalize(e.OldText)
		base, offsets := exact, positions
		if !strings.Contains(base, needle) {
			if mapping == nil {
				fuzzy, mapping = project(src, true)
			}
			needle, _ = project(needle, true)
			base, offsets = fuzzy, mapping
		}
		i := strings.Index(base, needle)
		if i < 0 || needle == "" || strings.LastIndex(base, needle) != i {
			return nil, errors.New("expected a unique match for oldText")
		}
		start, end := i, i+len(needle)
		if offsets != nil {
			start, end = offsets[start], offsets[end]
		}
		if start >= end {
			return nil, errors.New("ambiguous Unicode boundary")
		}
		value := strings.ReplaceAll(normalize(*e.NewText), "\n", lineEnding(src, start))
		spans = append(spans, span{start, end, value})
	}
	return spans, nil
}
