package replica

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

func nextUpload(ctx context.Context, source Outbox, after int64) (int64, io.ReadCloser, bool, error) {
	if source.Floor() > after {
		exporter, ok := source.(SnapshotExporter)
		if !ok {
			return 0, nil, false, ErrOutboxUnavailable
		}
		to, body, err := exporter.ExportSnapshot(ctx)
		if err != nil {
			return 0, nil, false, err
		}
		if body == nil || !chord.ValidSequence(to) || to <= after {
			if body != nil {
				_ = body.Close()
			}
			return 0, nil, false, errors.New("invalid outbox snapshot")
		}
		return to, body, true, nil
	}
	var output bytes.Buffer
	writer := gzip.NewWriter(&output)
	to, err := writeOutbox(ctx, source, after, writer)
	if err = errors.Join(err, writer.Close()); err != nil {
		return 0, nil, false, err
	}
	if to == after {
		return 0, nil, false, nil
	}
	return to, io.NopCloser(&output), false, nil
}

// Pi measures the JSON line in UTF-16 code units, including its newline.
// A single oversized commit gets a batch of its own.
const batchUnits = 8 << 20

func writeOutbox(ctx context.Context, source Outbox, after int64, w io.Writer) (int64, error) {
	limit := 10
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	enc.SetEscapeHTML(false)
	size := 0
	for size < batchUnits {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if after < source.Floor() {
			return 0, ErrOutboxUnavailable
		}
		page, err := source.Read(ctx, after, limit)
		if err != nil {
			return 0, err
		}
		if len(page) > limit {
			return 0, errors.New("outbox exceeded page limit")
		}
		start := size
		for _, c := range page {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			if c.Seq > source.Head() {
				return 0, errors.New("commit past local head")
			}
			if err := c.validate(after); err != nil {
				return 0, err
			}
			line.Reset()
			if err := enc.Encode(logLine{logVersion, c}); err != nil {
				return 0, err
			}
			units := 0
			for _, ch := range line.String() {
				units++
				if ch > 0xffff {
					units++
				}
			}
			if size != 0 && size+units > batchUnits {
				return after, nil
			}
			if _, err := w.Write(line.Bytes()); err != nil {
				return 0, err
			}
			size += units
			after = c.Seq
		}
		if len(page) < limit {
			break
		}
		limit = max(1, min(100, (1<<20)*len(page)/(size-start)))
	}
	return after, nil
}
