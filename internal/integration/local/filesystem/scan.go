package filesystem

import (
	"bufio"
	"context"
	"errors"
	"io"
	"math"
	"syscall"

	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"github.com/gonnafaraway/pi-go/internal/domain/execution"
)

type decodedBytes int64

func (n *decodedBytes) Write(data []byte) (int, error) {
	*n += decodedBytes(len(data))
	return len(data), nil
}

func ScanLines(ctx context.Context, file io.ReaderAt, start uint64, end *uint64) (execution.LineScan, error) {
	var result execution.LineScan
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
				return execution.LineScan{}, err
			}
			chunk, err := reader.ReadSlice('\n')
			if err != nil && !errors.Is(err, bufio.ErrBufferFull) && !errors.Is(err, io.EOF) {
				return execution.LineScan{}, err
			}
			pos += int64(len(chunk))
			if selected {
				if _, writeErr := writer.Write(chunk); writeErr != nil {
					return execution.LineScan{}, writeErr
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
				return execution.LineScan{}, closeErr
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
