// Package processgroup manages subprocess lifetimes for local and remote shells.
package processgroup

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"time"
)

// Timeout converts optional shell seconds to the millisecond wire format.
func Timeout(seconds *float64) (time.Duration, error) {
	if seconds == nil {
		return 0, nil
	}
	ms := *seconds * 1000
	if math.IsNaN(ms) || ms <= 0 || ms > math.MaxInt32 {
		return 0, errors.New("timeout must be positive and at most 2147483.647 seconds")
	}
	return time.Duration(math.Ceil(ms)) * time.Millisecond, nil
}

func Run(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cleanup, err := Start(cmd)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-ctx.Done():
		cleanup()
		<-done
		return ctx.Err()
	case err := <-done:
		cleanup()
		return err
	}
}
