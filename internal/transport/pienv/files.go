package pienv

import (
	"context"
	"errors"
	"time"
)

const ChunkSize = 4 << 20

func (c *Connection) release(handle int) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = c.Call(ctx, "close", object{"handle": handle}, nil, nil, nil)
}

// ReadFile reads a regular file up to limit bytes without following its final symlink.
func (c *Connection) ReadFile(ctx context.Context, path string, limit int64) ([]byte, error) {
	if limit < 0 {
		return nil, errors.New("negative read limit")
	}
	var opened struct {
		Handle int
		Info   struct{ Size int64 }
	}
	if _, err := c.Call(ctx, "open", object{"path": path, "noFollow": true}, nil, &opened, nil); err != nil {
		return nil, err
	}
	defer c.release(opened.Handle)
	if opened.Info.Size > limit {
		return nil, errors.New("file exceeds read limit")
	}
	var data []byte
	for {
		n := min(int64(ChunkSize), limit-int64(len(data)))
		if n < ChunkSize {
			n++
		}
		chunk, err := c.Call(
			ctx,
			"pread",
			object{"handle": opened.Handle, "offset": len(data), "length": n},
			nil,
			nil,
			nil,
		)
		if err != nil {
			return nil, err
		}
		if len(chunk) == 0 {
			return data, nil
		}
		if int64(len(chunk)) > limit-int64(len(data)) {
			return nil, errors.New("file exceeds read limit")
		}
		data = append(data, chunk...)
	}
}

// WriteFile streams a write using a single daemon handle for larger files.
func (c *Connection) WriteFile(ctx context.Context, path string, data []byte, appendData bool) error {
	var reply struct{ Handle int }
	n := min(len(data), ChunkSize)
	_, err := c.Call(
		ctx,
		"write",
		object{"path": path, "append": appendData, "keep": n < len(data)},
		data[:n],
		&reply,
		nil,
	)
	if err != nil || n == len(data) {
		return err
	}
	args := object{"handle": reply.Handle}
	for n < len(data) {
		end := n + min(ChunkSize, len(data)-n)
		if _, err = c.Call(ctx, "writeChunk", args, data[n:end], nil, nil); err != nil {
			c.release(reply.Handle)
			return err
		}
		n = end
	}
	_, err = c.Call(ctx, "close", args, nil, nil, nil)
	return err
}
