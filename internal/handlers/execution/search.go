package execution

import (
	"context"
	"encoding/json"
	"syscall"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filesearch"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func searchFrame(ctx context.Context, id uint32, s *filesearch.FileSearch, q operation) pienv.Frame {
	var err error
	var result filesearch.SearchResults
	limit := 20
	if q.Limit != nil {
		limit = *q.Limit
	}
	switch {
	case s == nil:
		err = syscall.EBADF
	case q.Query == nil || limit < 0:
		err = syscall.EINVAL
	default:
		result, err = s.Query(ctx, *q.Query, limit)
	}
	if err != nil {
		raw, _ := json.Marshal(failure(err))
		return pienv.Frame{Type: pienv.Failure, ID: id, JSON: raw}
	}
	raw, _ := json.Marshal(result)
	return pienv.Frame{Type: pienv.Result, ID: id, JSON: raw}
}
