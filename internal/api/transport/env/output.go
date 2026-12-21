package env

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unicode/utf8"
)

type (
	spillOptions  struct{ AfterBytes, AfterLines uint64 }
	windowOptions struct {
		MaxBytes, MaxLines            uint64
		MinIntervalMS, BytesPerSecond float64
	}
)

type omitted struct {
	Bytes           uint64 `json:"bytes"`
	Newlines        uint64 `json:"newlines"`
	EndsWithNewline bool   `json:"endsWithNewline"`
}
type segment struct {
	stream string
	data   []byte
}
type outputSink struct {
	mu             sync.Mutex
	id             uint32
	send           func(Frame) error
	spill          *spillOptions
	window         *windowOptions
	prefix         []byte
	lines          uint64
	file           *os.File
	path           string
	err            error
	segments       []segment
	size, newlines uint64
	skipped        omitted
	next           time.Time
	timer          *time.Timer
	closed         bool
}

// preserve sees raw bytes in arrival order, before either stream is decoded.
func (s *outputSink) preserve(data []byte) {
	if s.spill == nil || s.err != nil || len(data) == 0 {
		return
	}
	if s.file == nil {
		s.lines += uint64(bytes.Count(data, []byte{'\n'}))
		count := s.lines
		if data[len(data)-1] != '\n' {
			count++
		}
		if uint64(len(s.prefix)+len(data)) <= s.spill.AfterBytes && count <= s.spill.AfterLines {
			s.prefix = append(s.prefix, data...)
			return
		}
		dir, err := os.MkdirTemp("", "tmp-")
		if err != nil {
			s.err = err
			return
		}
		s.file, err = os.CreateTemp(dir, "pi-output-*.log")
		if err != nil {
			s.err = err
			return
		}
		s.path = s.file.Name()
		if _, err = s.file.Write(s.prefix); err != nil {
			s.err = err
			return
		}
		s.prefix = nil
	}
	_, s.err = s.file.Write(data)
}

func (s *outputSink) frame(stream string, data []byte, skip *omitted) error {
	meta := object{"kind": "output", "stream": stream}
	if skip != nil {
		meta["skipped"] = skip
	}
	raw, _ := json.Marshal(meta)
	return s.send(Frame{Event, s.id, raw, data})
}

func (s *outputSink) push(stream string, data []byte) error {
	if s.window == nil {
		return s.frame(stream, data, nil)
	}
	s.size += uint64(len(data))
	s.newlines += uint64(bytes.Count(data, []byte{'\n'}))
	n := len(s.segments)
	if n > 0 && s.segments[n-1].stream == stream {
		last := &s.segments[n-1]
		last.data = append(last.data, data...)
	} else {
		s.segments = append(s.segments, segment{stream, data})
	}
	if s.size > 4*(s.window.MaxBytes+1) || s.newlines > 4*(s.window.MaxLines+1) {
		s.trim()
	}
	if s.timer == nil {
		delay := time.Until(s.next)
		if delay <= 0 {
			return s.flush()
		}
		s.timer = time.AfterFunc(delay, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.closed {
				s.timer = nil
				s.err = errors.Join(s.err, s.flush())
			}
		})
	}
	return nil
}

// Retain enough complete UTF-8 characters to prove that every skipped byte
// falls outside the receiver's tail, including an extra byte or newline.
func (s *outputSink) trim() {
	for len(s.segments) > 0 {
		first := &s.segments[0]
		cut := 0
		for cut < len(first.data) {
			r, n := utf8.DecodeRune(first.data[cut:])
			lines := s.newlines
			if r == '\n' {
				lines--
			}
			if s.size-uint64(n) <= s.window.MaxBytes && lines <= s.window.MaxLines {
				break
			}
			s.size -= uint64(n)
			s.newlines = lines
			s.skipped.Bytes += uint64(n)
			if r == '\n' {
				s.skipped.Newlines++
			}
			s.skipped.EndsWithNewline = r == '\n'
			cut += n
		}
		if cut < len(first.data) {
			first.data = first.data[cut:]
			return
		}
		first.data = nil
		s.segments = s.segments[1:]
	}
}

func (s *outputSink) flush() error {
	if len(s.segments) == 0 {
		return nil
	}
	segments := s.segments
	skipped := s.skipped
	pace := float64(min(s.size, s.window.MaxBytes)) / max(1, s.window.BytesPerSecond)
	delay := max(pace, s.window.MinIntervalMS/1000)
	s.next = time.Now().Add(time.Duration(delay * float64(time.Second)))
	s.segments = nil
	s.size, s.newlines = 0, 0
	s.skipped = omitted{}
	if skipped.Bytes > 0 {
		var joined []byte
		for _, part := range segments {
			joined = append(joined, part.data...)
		}
		return s.frame(segments[len(segments)-1].stream, joined, &skipped)
	}
	for _, part := range segments {
		if err := s.frame(part.stream, part.data, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *outputSink) close() {
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.file != nil {
		s.err = errors.Join(s.err, s.file.Close())
	}
	if s.err != nil {
		s.path = ""
		s.err = fmt.Errorf("preserving shell output: %w", s.err)
	}
	s.err = errors.Join(s.err, s.flush())
}
