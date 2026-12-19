package env

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"syscall"

	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// LineScan separates raw file offsets from decoded UTF-8 byte lengths.
type LineScan struct {
	Newlines       int64 `json:"newlines"`
	Start          int64 `json:"start"`
	End            int64 `json:"end"`
	FirstLineEnd   int64 `json:"firstLineEnd"`
	LastLineStart  int64 `json:"lastLineStart"`
	SelectedBytes  int64 `json:"selectedBytes"`
	FirstLineBytes int64 `json:"firstLineBytes"`
}

// ScanLines locates the zero-based half-open range [start,end). Nil end selects through EOF.
func (c *Connection) ScanLines(ctx context.Context, handle int, start uint64, end *uint64) (LineScan, error) {
	var result LineScan
	fields := object{"handle": handle, "startLine": start}
	if end != nil {
		fields["endLine"] = *end
	}
	_, err := c.Call(ctx, "scanLines", fields, nil, &result, nil)
	return result, err
}

type decodedBytes int64

func (n *decodedBytes) Write(data []byte) (int, error) {
	*n += decodedBytes(len(data))
	return len(data), nil
}

func scanLines(ctx context.Context, file io.ReaderAt, start uint64, end *uint64) (LineScan, error) {
	var result LineScan
	if end != nil && *end <= start {
		return result, syscall.EINVAL
	}
	reader := bufio.NewReaderSize(io.NewSectionReader(file, 0, math.MaxInt64), 128<<10)
	var pos int64
	var count decodedBytes
	decoder := unicode.UTF8.NewDecoder()
	if start == 0 {
		decoder = unicode.UTF8BOM.NewDecoder()
	}
	writer := transform.NewWriter(&count, decoder)
	for line := uint64(0); ; line++ {
		selected := line >= start && (end == nil || line < *end)
		if line == start {
			result.Start = pos
		}
		if selected {
			result.LastLineStart = pos
		}
		for {
			if err := ctx.Err(); err != nil {
				return LineScan{}, err
			}
			chunk, err := reader.ReadSlice('\n')
			if err != nil && !errors.Is(err, bufio.ErrBufferFull) && !errors.Is(err, io.EOF) {
				return LineScan{}, err
			}
			pos += int64(len(chunk))
			if selected {
				if _, writeErr := writer.Write(chunk); writeErr != nil {
					return LineScan{}, writeErr
				}
			}
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			newline := int64(0)
			if err == nil {
				newline = 1
				result.Newlines++
			} else if closeErr := writer.Close(); closeErr != nil {
				return LineScan{}, closeErr
			}
			if selected {
				result.End = pos - newline
				result.SelectedBytes = int64(count) - newline
				if line == start {
					result.FirstLineEnd = result.End
					result.FirstLineBytes = result.SelectedBytes
				}
			}
			if err != nil {
				if line < start {
					result.Start = pos
					result.End = pos
					result.FirstLineEnd = pos
					result.LastLineStart = pos
				}
				return result, nil
			}
			break
		}
	}
}

func scanFrame(ctx context.Context, id uint32, file *os.File, q operation) Frame {
	var result LineScan
	var err error
	switch {
	case file == nil:
		err = syscall.EBADF
	case q.StartLine == nil:
		err = syscall.EINVAL
	default:
		result, err = scanLines(ctx, file, *q.StartLine, q.EndLine)
	}
	if err != nil {
		remote := failure(err)
		if errors.Is(err, context.Canceled) {
			remote.Code = "aborted"
		}
		raw, _ := json.Marshal(remote)
		return Frame{Type: Failure, ID: id, JSON: raw}
	}
	raw, _ := json.Marshal(result)
	return Frame{Type: Result, ID: id, JSON: raw}
}
