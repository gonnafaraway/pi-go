package llm

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// readEvents joins SSE data fields. The consumer returns io.EOF only for a
// protocol terminal event. A closed socket by itself cannot complete a turn.
func readEvents(r io.Reader, consume func([]byte) error) error {
	finished := false
	err := scanEvents(r, func(data []byte) error {
		if bytes.Equal(data, []byte("[DONE]")) {
			return nil
		}
		err := consume(data)
		finished = errors.Is(err, io.EOF)
		return err
	})
	if err == nil && !finished {
		return io.ErrUnexpectedEOF
	}
	return err
}

// scanEvents reads complete data frames until a clean EOF or a consumer stop.
func scanEvents(r io.Reader, consume func([]byte) error) error {
	const maxEvent = 8 << 20
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxEvent)
	scanner.Split(eventLines())
	var data bytes.Buffer
	flush := func() error {
		body := bytes.TrimSpace(data.Bytes())
		defer data.Reset()
		if len(body) == 0 {
			return nil
		}
		return consume(body)
	}
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			if err := flush(); err != nil {
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			}
			continue
		}
		value, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		if data.Len()+len(value)+1 > maxEvent {
			return errors.New("SSE event exceeds 8 MiB")
		}
		data.Write(bytes.TrimPrefix(value, []byte(" ")))
		data.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if err := flush(); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return nil
}

// eventLines accepts CR, LF and CRLF, including a CRLF split across reads.
func eventLines() bufio.SplitFunc {
	offset := 0
	skipLF := false
	return func(data []byte, atEOF bool) (int, []byte, error) {
		if len(data) == 0 {
			return 0, nil, nil
		}
		prefix := 0
		if skipLF {
			skipLF = false
			if data[0] == '\n' {
				data = data[1:]
				prefix = 1
				if len(data) == 0 {
					return prefix, nil, nil
				}
			}
		}
		if i := bytes.IndexAny(data[offset:], "\r\n"); i >= 0 {
			end := offset + i
			offset = 0
			skipLF = data[end] == '\r'
			return prefix + end + 1, data[:end], nil
		}
		if atEOF {
			return prefix + len(data), data, nil
		}
		offset = len(data)
		return prefix, nil, nil
	}
}
