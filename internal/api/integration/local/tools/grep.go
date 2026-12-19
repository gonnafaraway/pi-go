package tools

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
)

type grepLine struct {
	text      string
	truncated bool
}

// Pi limits displayed lines in UTF-16 units. Do not cut a surrogate pair.
func previewLine(line []byte) grepLine {
	if len(line) > 500 {
		units := 0
		for i := 0; i < len(line); {
			r, n := utf8.DecodeRune(line[i:])
			units += utf16.RuneLen(r)
			if units > 500 {
				return grepLine{string(line[:i]) + "... [truncated]", true}
			}
			i += n
		}
	}
	return grepLine{text: string(line)}
}

func (w *output) line(path string, n int, line grepLine, match bool) {
	w.longLines = w.longLines || line.truncated
	if match {
		_, _ = fmt.Fprintf(w, "%s:%d: %s\n", path, n, line.text)
	} else {
		_, _ = fmt.Fprintf(w, "%s-%d- %s\n", path, n, line.text)
	}
}

// Reuse a fixed buffer across files. The scanner can grow privately for long lines.
var grepBuffers = sync.Pool{New: func() any { return new([64 << 10]byte) }}

func grep(ctx context.Context, file, rel string, re *regexp.Regexp, out *output, a *args) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	scan := bufio.NewScanner(f)
	buf := grepBuffers.Get().(*[64 << 10]byte)
	defer grepBuffers.Put(buf)
	scan.Buffer(buf[:], 4<<20)
	var before []grepLine
	if a.Context > 0 {
		before = make([]grepLine, a.Context)
	}
	last, through := 0, 0
	prefix, literal := re.LiteralPrefix()
	literal = literal && re.String() == regexp.QuoteMeta(prefix)
	for i := 1; scan.Scan(); i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		data := scan.Bytes()
		if bytes.IndexByte(data, 0) >= 0 {
			return nil
		}
		var matched bool
		if literal {
			matched = bytes.Contains(data, []byte(prefix))
		} else {
			matched = re.Match(data)
		}
		if matched && a.Limit > 0 {
			for j := max(last+1, i-len(before)); j < i; j++ {
				out.line(rel, j, before[j%len(before)], false)
			}
			out.line(rel, i, previewLine(data), true)
			through = i + a.Context
			last = i
			a.Limit--
		} else {
			if matched {
				out.limited = true
			}
			if i <= through {
				out.line(rel, i, previewLine(data), false)
				last = i
			} else if len(before) > 0 && a.Limit > 0 {
				before[i%len(before)] = previewLine(data)
			}
		}
		if out.limited && i >= through || len(out.data) > maxBytes {
			return nil
		}
	}
	return scan.Err()
}
