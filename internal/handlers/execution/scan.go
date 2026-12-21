package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"syscall"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filesystem"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func scanFrame(ctx context.Context, id uint32, file *os.File, q operation) pienv.Frame {
	var result pienv.LineScan
	var err error
	switch {
	case file == nil:
		err = syscall.EBADF
	case q.StartLine == nil:
		err = syscall.EINVAL
	default:
		result, err = filesystem.ScanLines(ctx, file, *q.StartLine, q.EndLine)
	}
	if err != nil {
		remote := failure(err)
		if errors.Is(err, context.Canceled) {
			remote.Code = "aborted"
		}
		raw, _ := json.Marshal(remote)
		return pienv.Frame{Type: pienv.Failure, ID: id, JSON: raw}
	}
	raw, _ := json.Marshal(result)
	return pienv.Frame{Type: pienv.Result, ID: id, JSON: raw}
}
