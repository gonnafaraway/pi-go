package env

import (
	"context"
	"encoding/json"
	"syscall"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/filesearch"
)

func searchFrame(ctx context.Context, id uint32, s *filesearch.FileSearch, q operation) Frame {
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
		return Frame{Type: Failure, ID: id, JSON: raw}
	}
	raw, _ := json.Marshal(result)
	return Frame{Type: Result, ID: id, JSON: raw}
}
