package pienv

import (
	"context"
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
