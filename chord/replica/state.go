package replica

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
)

// SyncState is a per-device bookmark. Keep the local state directory
// separate from the shared backup directory.
type SyncState struct {
	SyncedHead int64  `json:"syncedHead"`
	SyncedHash string `json:"syncedHash,omitempty"`
	Pulling    *int64 `json:"pulling,omitempty"`
}

func (s SyncState) valid() bool {
	return validSeq(s.SyncedHead) && (s.Pulling == nil || validSeq(*s.Pulling))
}

// A torn or missing local bookmark is recoverable. The remote still owns
// every published slot and will identify retries by their device.
func (d *Directory) LoadState(ctx context.Context, id string) (SyncState, error) {
	if err := ctx.Err(); err != nil {
		return SyncState{}, err
	}
	if err := checkID(id); err != nil {
		return SyncState{}, err
	}
	data, err := d.root.ReadFile(id + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return SyncState{}, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	return parseState(data), nil
}

func parseState(data []byte) SyncState {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return SyncState{}
	}
	var state SyncState
	for name, dest := range map[string]any{
		"syncedHead": &state.SyncedHead, "syncedHash": &state.SyncedHash, "pulling": &state.Pulling,
	} {
		if raw, ok := fields[name]; ok && (string(raw) == "null" || json.Unmarshal(raw, dest) != nil) {
			return SyncState{}
		}
	}
	if !state.valid() {
		return SyncState{}
	}
	return state
}

func (d *Directory) SaveState(ctx context.Context, id string, state SyncState) error {
	if !state.valid() {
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
