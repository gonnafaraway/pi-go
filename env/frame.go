// Package env implements the Pi execution environment v1 framed protocol.
package env

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

const (
	Request byte = iota + 1
	Result
	Failure
	Event
	Cancel
	Ping
)
const MaxFrame = 16 << 20

type Frame struct {
	Type byte
	ID   uint32
	JSON json.RawMessage
	Data []byte
}
type Error struct {
	SpillPath string `json:"spillPath,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Path      string `json:"path,omitempty"`
	Syscall   string `json:"syscall,omitempty"`
	Lost      bool   `json:"lost,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func ReadFrame(r io.Reader) (Frame, error) {
	var header [13]byte
	if _, err := io.ReadFull(r, header[:4]); err != nil {
		return Frame{}, err
	}
	size := binary.BigEndian.Uint32(header[:4])
	if size < 9 || size > MaxFrame {
		return Frame{}, errors.New("invalid pi-env frame length")
	}
	if _, err := io.ReadFull(r, header[4:]); err != nil {
		return Frame{}, err
	}
	n := binary.BigEndian.Uint32(header[9:])
	if n > size-9 {
		return Frame{}, errors.New("invalid pi-env JSON length")
	}
	payload := make([]byte, size-9)
	if _, err := io.ReadFull(r, payload); err != nil {
		return Frame{}, err
	}
	return Frame{header[4], binary.BigEndian.Uint32(header[5:9]), payload[:n:n], payload[n:]}, nil
}

func WriteFrame(w io.Writer, f Frame) error {
	if len(f.JSON) == 0 {
		f.JSON = json.RawMessage("{}")
	}
	if len(f.JSON)+len(f.Data) > MaxFrame-9 {
		return errors.New("pi-env frame exceeds 16 MiB")
	}
	if !utf8.Valid(f.JSON) || !json.Valid(f.JSON) {
		return errors.New("invalid frame JSON")
	}
	var header [13]byte
	binary.BigEndian.PutUint32(header[:4], uint32(9+len(f.JSON)+len(f.Data)))
	header[4] = f.Type
	binary.BigEndian.PutUint32(header[5:9], f.ID)
	binary.BigEndian.PutUint32(header[9:], uint32(len(f.JSON)))
	for _, part := range [][]byte{header[:], f.JSON, f.Data} {
		if len(part) == 0 {
			continue
		}
		n, err := w.Write(part)
		if err != nil {
			return err
		}
		if n != len(part) {
			return io.ErrShortWrite
		}
	}
	return nil
}

func resultFrame(id uint32, result any, err error) Frame {
	kind := Result
	if err != nil {
		kind = Failure
		result = failure(err)
	}
	raw, _ := json.Marshal(result)
	return Frame{Type: kind, ID: id, JSON: raw}
}
