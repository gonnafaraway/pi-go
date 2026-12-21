package chord

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDirectoryWritersAreIndependent(t *testing.T) {
	d, err := OpenDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	release, err := d.begin(ctx, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := d.PutMeta(ctx, "other", map[string]any{"title": "second"}); err != nil {
		t.Fatal(err)
	}
	waiting, stop := context.WithTimeout(ctx, 10*time.Millisecond)
	defer stop()
	if err := d.PutMeta(waiting, "first", map[string]any{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
