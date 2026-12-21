package chord

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

// A torn or missing local bookmark is recoverable. The remote still owns
// every published slot and will identify retries by their device.
func (d *Directory) LoadState(ctx context.Context, id string) (chord.SyncState, error) {
	if err := ctx.Err(); err != nil {
		return chord.SyncState{}, err
	}
	if err := chord.CheckID(id); err != nil {
		return chord.SyncState{}, err
	}
	data, err := d.root.ReadFile(id + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return chord.SyncState{}, nil
	}
	if err != nil {
		return chord.SyncState{}, err
	}
	return parseState(data), nil
}

func parseState(data []byte) chord.SyncState {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return chord.SyncState{}
	}
	var state chord.SyncState
	for name, dest := range map[string]any{
		"syncedHead": &state.SyncedHead, "syncedHash": &state.SyncedHash, "pulling": &state.Pulling,
	} {
		if raw, ok := fields[name]; ok && (string(raw) == "null" || json.Unmarshal(raw, dest) != nil) {
			return chord.SyncState{}
		}
	}
	if !state.Valid() {
		return chord.SyncState{}
	}
	return state
}

func (d *Directory) SaveState(ctx context.Context, id string, state chord.SyncState) error {
	if !state.Valid() {
		return errors.New("invalid sync state")
	}
	finish, err := d.begin(ctx, id)
	if err != nil {
		return err
	}
	defer finish()
	return d.writeJSON(ctx, id+".json", state)
}

func (d *Directory) DeleteState(ctx context.Context, id string) error {
	finish, err := d.begin(ctx, id)
	if err != nil {
		return err
	}
	defer finish()
	return d.remove(id + ".json")
}
