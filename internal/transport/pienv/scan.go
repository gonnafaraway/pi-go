package pienv

import (
	"context"

	"github.com/gonnafaraway/pi-go/internal/domain/execution"
)

// LineScan separates raw file offsets from decoded UTF-8 byte lengths.
type LineScan = execution.LineScan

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
