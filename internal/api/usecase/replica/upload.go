package replica

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

// Outbox exposes ordered local commits. Read returns at most limit commits
// strictly after the requested sequence. Trim drops acknowledged commits.
type Outbox interface {
	Head() int64
	Floor() int64
	Read(ctx context.Context, after int64, limit int) ([]Commit, error)
	Trim(ctx context.Context, through int64) error
}

// SnapshotExporter is optional. When local compaction has discarded part of
// the requested history, export the complete state and its matching head.
type SnapshotExporter interface {
	ExportSnapshot(context.Context) (int64, io.ReadCloser, error)
}

type BatchWriter interface {
	PutBatch(ctx context.Context, id string, batch chord.BatchInfo, body io.Reader) (chord.PutResult, error)
}

type StateStore interface {
	LoadState(ctx context.Context, id string) (chord.SyncState, error)
	SaveState(ctx context.Context, id string, state chord.SyncState) error
}

type Uploader struct {
	Device string
	Remote BatchWriter
	Local  StateStore
}

type UploadResult struct {
	Type       string `json:"type"`
	Head       *int64 `json:"head,omitempty"`
	SyncedHead *int64 `json:"syncedHead,omitempty"`
	At         *int64 `json:"at,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

var ErrOutboxUnavailable = errors.New("outbox no longer contains the requested history")

// Upload advances a single session. Save the bookmark before trimming so a
// crash can only cause a repeat of an already accepted slot, never a lost edit.
func (u Uploader) Upload(ctx context.Context, id string, source Outbox) (UploadResult, error) {
	if err := ctx.Err(); err != nil {
		return UploadResult{}, err
	}
	if u.Device == "" || u.Remote == nil || u.Local == nil || source == nil {
		return UploadResult{}, errors.New("incomplete upload configuration")
	}
	saved, err := u.Local.LoadState(ctx, id)
	if err != nil {
		return UploadResult{}, err
	}
	if !saved.Valid() {
		return UploadResult{}, errors.New("invalid sync state")
	}
	synced := saved.SyncedHead
	if saved.Pulling != nil && source.Head() <= *saved.Pulling {
		synced = source.Head()
	}
	if saved.SyncedHash != "" && synced == saved.SyncedHead {
		hash, err := commitHash(ctx, source, synced)
		if err != nil {
			return UploadResult{}, err
		}
		if hash != "" && hash != saved.SyncedHash {
			return behind(source.Head(), synced), nil
		}
	}
	outcome := UploadResult{Type: "idle"}
	for {
		if err := ctx.Err(); err != nil {
			return UploadResult{}, err
		}
		head := source.Head()
		if !chord.ValidSequence(head) || !chord.ValidSequence(source.Floor()) || source.Floor() > head {
			return UploadResult{}, errors.New("invalid outbox range")
		}
		if head == synced {
			return outcome, nil
		}
		if head < synced {
			return behind(head, synced), nil
		}
		to, body, archive, err := nextUpload(ctx, source, synced)
		if err != nil {
			return UploadResult{}, err
		}
		if body == nil {
			return UploadResult{}, ErrOutboxUnavailable
		}
		batch := chord.BatchInfo{After: synced, To: to, Device: u.Device, Archive: archive}
		result, err := u.Remote.PutBatch(ctx, id, batch, body)
		if err = errors.Join(err, body.Close()); err != nil {
			return UploadResult{}, err
		}
		next, stopped, err := u.accept(result, synced, to)
		if err != nil || stopped.Type != "" {
			return stopped, err
		}
		synced = next
		if result.Type == "created" {
			outcome = UploadResult{Type: "uploaded", Head: &to}
		}
		hash, err := commitHash(ctx, source, synced)
		if err != nil {
			return UploadResult{}, err
		}
		if err := u.Local.SaveState(ctx, id, chord.SyncState{SyncedHead: synced, SyncedHash: hash}); err != nil {
			return UploadResult{}, err
		}
		if through := min(synced, source.Head()); through > source.Floor() {
			if err := source.Trim(ctx, through); err != nil {
				return UploadResult{}, err
			}
		}
	}
}

func behind(head, synced int64) UploadResult {
	return UploadResult{Type: "behind", Head: &head, SyncedHead: &synced}
}

func commitHash(ctx context.Context, source Outbox, seq int64) (string, error) {
	if seq <= source.Floor() || seq > source.Head() {
		return "", nil
	}
	items, err := source.Read(ctx, seq-1, 1)
	if err != nil || len(items) == 0 || items[0].Seq != seq {
		return "", err
	}
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(logLine{logVersion, items[0]}); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (u Uploader) accept(result chord.PutResult, synced, to int64) (int64, UploadResult, error) {
	switch result.Type {
	case "refused":
		return 0, UploadResult{Type: "refused", Reason: result.Reason}, nil
	case "not_head":
		if result.Head == nil {
			return 0, UploadResult{}, errors.New("remote omitted its head")
		}
		if *result.Head == 0 {
			return 0, UploadResult{Type: "remote_empty", At: &synced}, nil
		}
		return 0, UploadResult{Type: "diverged", At: &synced}, nil
	case "exists":
		if result.Device != u.Device {
			return 0, UploadResult{Type: "diverged", At: &synced}, nil
		}
		if result.To <= synced || !chord.ValidSequence(result.To) {
			return 0, UploadResult{}, errors.New("remote slot did not advance")
		}
		return result.To, UploadResult{}, nil
	case "created":
		return to, UploadResult{}, nil
	default:
		return 0, UploadResult{}, fmt.Errorf("unknown upload outcome %q", result.Type)
	}
}
