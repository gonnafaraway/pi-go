package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filewatch"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func watchFrame(ctx context.Context, id uint32, q operation, send func(pienv.Frame) error) pienv.Frame {
	failed := func(err error) pienv.Frame {
		raw, _ := json.Marshal(failure(err))
		return pienv.Frame{Type: pienv.Failure, ID: id, JSON: raw}
	}
	w, err := filewatch.New(
		filewatch.Options{
			Targets:        q.Targets,
			Mode:           q.Mode,
			MaxDirectories: q.MaxDirectories,
			PollIntervalMS: q.PollIntervalMS,
		},
	)
	if err != nil {
		return failed(err)
	}
	defer w.Close()
	state, err := w.Sync(ctx)
	if err != nil {
		return failed(err)
	}
	emit := func(body object) error {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if len(raw) > pienv.MaxFrame-9 {
			raw = []byte(`{"kind":"change","overflow":true}`)
		}
		return send(pienv.Frame{Type: pienv.Event, ID: id, JSON: raw})
	}
	if err := emit(object{"kind": "ready", "mode": w.Mode()}); err != nil {
		return failed(err)
	}
	onChange := func(change filewatch.Change) error {
		if change.Overflow {
			return emit(object{"kind": "change", "mode": "polling", "overflow": true})
		}
		return emit(object{"kind": "change", "paths": change.Paths})
	}
	if err := w.Run(ctx, state, onChange); err != nil && ctx.Err() == nil {
		code := "invalid"
		if errors.Is(err, os.ErrPermission) {
			code = "permission_denied"
		}
		if err := emit(object{"kind": "error", "code": code, "message": err.Error()}); err != nil {
			return failed(err)
		}
	}
	return pienv.Frame{Type: pienv.Result, ID: id, JSON: []byte("{}")}
}
