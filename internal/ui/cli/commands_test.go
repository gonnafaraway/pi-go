package cli

import (
	"context"
	"errors"
	"io"
)

func runCommand(ctx context.Context, args []string, out, stderr io.Writer) error {
	_, handled, err := Dispatch(ctx, args, nil, out, stderr)
	if !handled && err == nil {
		return errors.New("command did not match")
	}
	return err
}
