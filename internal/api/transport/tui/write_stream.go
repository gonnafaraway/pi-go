package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Preview only the write tool's string fields. The executor and the journal
// always receive the provider's final arguments, never a partial value.
type writePreviews []fileCall

const maxWritePreview = 64 << 10

func (s *terminalStream) acceptWrite(update *agent.Update) bool {
	if update == nil || update.Type != "toolcall_delta" || update.Partial == nil || update.Delta == "" {
		return false
	}
	i := update.ContentIndex
	if i < 0 || i >= len(update.Partial.Content) {
		return false
	}
	b := update.Partial.Content[i]
	if b.Type != "toolCall" || b.Name != "write" {
		return false
	}
	if s.writes == nil {
		s.writes = make(map[int][]byte)
	}
	raw, ok := s.writes[i]
	if !ok && len(s.writes) >= 16 || len(raw) >= maxWritePreview {
		return false
	}
	n := min(len(update.Delta), maxWritePreview-len(raw))
	s.writes[i] = append(raw, update.Delta[:n]...)
	s.writesChanged = true
	return true
}

func (s *terminalStream) writeFrame() writePreviews {
	var frame writePreviews
	for _, i := range slices.Sorted(maps.Keys(s.writes)) {
		args := previewWrite(s.writes[i])
		if args.Path != "" || args.Content != "" {
			frame = append(frame, args)
		}
	}
	return frame
}

func previewWrite(raw []byte) fileCall {
	var args fileCall
	dec := json.NewDecoder(bytes.NewReader(raw))
	if first, err := dec.Token(); err != nil || first != json.Delim('{') {
		return args
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			break
		}
		start := dec.InputOffset()
		token, err := dec.Token()
		value, ok := token.(string)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			value, ok = partialString(raw[start:])
		}
		if !ok {
			break
		}
		switch key {
		case "path":
			args.Path = value
		case "file_path":
			args.FilePath = value
		case "content":
			args.Content = value
		}
		if err != nil {
			break
		}
	}
	if args.FilePath != "" {
		args.Path = args.FilePath
	}
	return args
}

// Withhold a split escape (including a partial Unicode sequence) and an
// incomplete UTF-8 suffix. Let encoding/json decode the rest of the string.
func partialString(raw []byte) (string, bool) {
	raw = bytes.TrimLeft(raw, " \t\r\n:")
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	for i := 1; i < len(raw); i++ {
		if raw[i] == '\\' {
			if i+1 == len(raw) {
				raw = raw[:i]
				break
			}
			if raw[i+1] == 'u' {
				if i+6 > len(raw) {
					raw = raw[:i]
					break
				}
				i += 5
			} else {
				i++
			}
		} else if raw[i] >= utf8.RuneSelf {
			if !utf8.FullRune(raw[i:]) {
				raw = raw[:i]
				break
			}
			_, n := utf8.DecodeRune(raw[i:])
			i += n - 1
		}
	}
	var value string
	err := json.Unmarshal(append(slices.Clone(raw), '"'), &value)
	return value, err == nil
}

func (s *screen) renderWrites(frame writePreviews) {
	var out strings.Builder
	for _, file := range frame {
		out.WriteString(
			"\n" + s.colors.style("muted").
				Render("… write") +
				" " + s.colors.style("accent").
				Render(displayPath(file.Path)) +
				"\n",
		)
		out.WriteString(s.filePreview(file.Path, file.Content))
	}
	s.stream.files = frame
	s.stream.writeText = out.String()
}
