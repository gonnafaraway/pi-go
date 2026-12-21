package durable_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type receiptTool struct{ *fixture }

func (f receiptTool) Execute(ctx context.Context, _ string, _ json.RawMessage) (string, error) {
	if f.calls.Add(1) != 1 {
		return "", errors.New("duplicate execution")
	}
	if err := durable.SaveToolState(ctx, json.RawMessage(`{"job":42}`)); err != nil {
		return "", err
	}
	close(f.started)
	<-ctx.Done()
	return "", ctx.Err()
}

func TestRecoverToolReceipt(t *testing.T) {
	if err := durable.SaveToolState(t.Context(), json.RawMessage("1")); !errors.Is(err, durable.ErrIdle) {
		t.Fatal(err)
	}
	for _, ext := range []string{".jsonl", ".sqlite"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "state"+ext)
			f := receiptTool{&fixture{started: make(chan struct{})}}
			var recovered atomic.Int32
			restore := func(_ context.Context, b pi.Block, data json.RawMessage) ([]pi.Block, error) {
				if b.Name != "write" || b.ID != "one" || string(data) != `{"job":42}` {
					return nil, fmt.Errorf("wrong receipt %s", data)
				}
				recovered.Add(1)
				return []pi.Block{{Type: "text", Text: "collected"}}, nil
			}
			opts := durable.Options{Tools: f, Model: f, RecoverTools: map[string]durable.ToolRecovery{"write": restore}}
			h := open(t, path, opts)
			sub, err := h.Root().Submit(durable.Input{Text: "run"})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-f.started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			next := open(t, path, opts)
			result, err := next.Root().Submission(sub.ID()).Wait(ctx)
			if err != nil || result.Status != "done" {
				t.Fatal(result, err)
			}
			v, err := next.Root().View()
			if err != nil || len(v.Messages) != 4 {
				t.Fatal(err, len(v.Messages))
			}
			msg := v.Messages[2]
			if msg.IsError || msg.Content[0].Text != "collected" || f.calls.Load() != 1 || recovered.Load() != 1 {
				t.Fatal(v, err, f.calls.Load(), recovered.Load())
			}
		})
	}
}
