package tools

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

// shellOutput keeps the tail in memory. On overflow it also persists the
// complete stream so skipped diagnostics can be read with the read tool.
type shellOutput struct {
	tail      []byte
	file      *os.File
	err       error
	lines     int
	truncated bool
}

func (w *shellOutput) Write(p []byte) (int, error) {
	w.lines += bytes.Count(p, []byte{'\n'})
	if !w.truncated && (len(w.tail)+len(p) > maxBytes || w.lines > 2000) {
		w.truncated = true
		w.file, w.err = os.CreateTemp("", "pi-output-*.log")
		if w.err == nil {
			_, w.err = w.file.Write(w.tail)
		}
	}
	if w.file != nil && w.err == nil {
		_, w.err = w.file.Write(p)
	}
	w.tail = append(w.tail, p...)
	if len(w.tail) > maxBytes {
		w.tail = w.tail[len(w.tail)-maxBytes:]
	}
	return len(p), nil
}

func (w *shellOutput) close() {
	if w.file != nil {
		_ = w.file.Close()
	}
}

func (w *shellOutput) String() string {
	text := strings.ToValidUTF8(string(w.tail), "�")
	if !w.truncated {
		return text
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > 2000 {
		lines = lines[len(lines)-2000:]
	}
	text = strings.Join(lines, "\n")
	if w.err != nil {
		return fmt.Sprintf("%s\n[truncated; could not save full output: %v]", text, w.err)
	}
	return fmt.Sprintf("%s\n[truncated; full output: %s]", text, w.file.Name())
}
