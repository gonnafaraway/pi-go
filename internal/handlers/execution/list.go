package execution

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filesystem"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func listingFrame(ctx context.Context, id uint32, q operation) pienv.Frame {
	result, err := filesystem.List(ctx, q.Path, q.ListOptions, pienv.MaxFrame-(64<<10))
	if err != nil {
		e := failure(err)
		if errors.Is(err, context.Canceled) {
			e.Code = "aborted"
		}
		raw, _ := json.Marshal(e)
		return pienv.Frame{Type: pienv.Failure, ID: id, JSON: raw}
	}
	raw, _ := json.Marshal(object{"count": result.Count, "truncated": result.Truncated})
	return pienv.Frame{Type: pienv.Result, ID: id, JSON: raw, Data: result.Data}
}
