// Package replica reads Pi Chord snapshots and ordered outbox batches.
package replica

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

const (
	logVersion   = 2
	maxLineBytes = 64 << 20
)

type Commit struct {
	Seq    int64             `json:"seq"`
	NextID int64             `json:"nextId"`
	Writes []json.RawMessage `json:"writes"`
}

type logLine struct {
	Version int `json:"v"`
	Commit
}

func (c Commit) validate(previous int64) error {
	if c.Seq <= previous || c.Seq > chord.MaxSafeInteger {
		return errors.New("expected an increasing commit sequence")
	}
	if c.NextID < -chord.MaxSafeInteger || c.NextID > chord.MaxSafeInteger {
		return errors.New("invalid next id")
	}
	if c.Writes == nil {
		return errors.New("missing write array")
	}
	return nil
}

// EncodeBatch writes the v2 envelope as gzip-compressed JSON lines. The caller
// must discard partial output on any failure, including a failed final flush.
func EncodeBatch(ctx context.Context, w io.Writer, commits iter.Seq[Commit]) error {
	return encode(ctx, w, func(emit func(any) error) error {
		var previous int64
		for c := range commits {
			if err := c.validate(previous); err != nil {
				return err
			}
			if err := emit(logLine{logVersion, c}); err != nil {
				return err
			}
			previous = c.Seq
		}
		return nil
	})
}

func encode(ctx context.Context, dst io.Writer, produce func(func(any) error) error) error {
	w := gzip.NewWriter(dst)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	err := produce(func(data any) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return enc.Encode(data)
	})
	return errors.Join(err, ctx.Err(), w.Close())
}

// DecodeBatch validates envelopes incrementally. A visitor can be called
// before the gzip checksum is known. Publish its work only on success.
func DecodeBatch(ctx context.Context, r io.Reader, visit func(Commit) error) error {
	var previous int64
	return lines(ctx, r, false, func(data []byte) error {
		var row struct {
			Version int               `json:"v"`
			Seq     int64             `json:"seq"`
			NextID  *int64            `json:"nextId"`
			Writes  []json.RawMessage `json:"writes"`
		}
		if err := json.Unmarshal(data, &row); err != nil {
			return err
		}
		if row.Version != logVersion || row.NextID == nil {
			return errors.New("invalid Chord log envelope")
		}
		c := Commit{row.Seq, *row.NextID, row.Writes}
		if err := c.validate(previous); err != nil {
			return err
		}
		previous = c.Seq
		return visit(c)
	})
}

func lines(ctx context.Context, r io.Reader, snapshot bool, visit func([]byte) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	z, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = z.Close() }()
	reader := bufio.NewReaderSize(z, 64<<10)
	var line []byte
	for n := 1; ; {
		if err := ctx.Err(); err != nil {
			return err
		}
		part, readErr := reader.ReadSlice('\n')
		if len(line)+len(part) > maxLineBytes {
			return fmt.Errorf("line %d exceeds the size limit", n)
		}
		line = append(line, part...)
		switch {
		case errors.Is(readErr, bufio.ErrBufferFull):
			continue
		case errors.Is(readErr, io.EOF):
			if len(line) == 0 {
				return nil
			}
			if !snapshot {
				return fmt.Errorf("unterminated log line %d", n)
			}
		case readErr == nil:
		default:
			return readErr
		}
		if !utf8.Valid(line) {
			return fmt.Errorf("line %d is not UTF-8", n)
		}
		if !snapshot || len(bytes.TrimSpace(line)) > 0 {
			if err := visit(line); err != nil {
				return fmt.Errorf("line %d: %w", n, err)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		line = line[:0]
		n++
	}
}
