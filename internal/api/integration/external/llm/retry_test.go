package llm

import (
	"context"
	"testing"
	"time"
)

func TestAbortOnlyActiveRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var control RetryControl
	result := make(chan error, 1)
	go func() { result <- control.wait(ctx, time.Minute) }()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			control.Abort()
		case err := <-result:
			if err == nil || err.Error() != "retry cancelled" {
				t.Fatal(err)
			}
			if err = control.wait(ctx, time.Millisecond); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}
