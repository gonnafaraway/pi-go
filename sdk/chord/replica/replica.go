// Package replica reads Pi Chord snapshots and ordered outbox batches.
package replica

import (
	"context"
	"encoding/json"
	"io"
	"iter"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
	folder "github.com/gonnafaraway/pi-go/internal/api/repository/chord"
	syncer "github.com/gonnafaraway/pi-go/internal/api/usecase/replica"
)

type (
	BackupRemote     = syncer.BackupRemote
	Bookmarks        = syncer.Bookmarks
	BackupStatus     = syncer.BackupStatus
	BackupOptions    = syncer.BackupOptions
	Backup           = syncer.Backup
	Commit           = syncer.Commit
	CopyPointer      = chord.CopyPointer
	Directory        = folder.Directory
	SessionSummary   = chord.SessionSummary
	PutResult        = chord.PutResult
	Record           = syncer.Record
	Document         = syncer.Document
	PageOptions      = syncer.PageOptions
	Page             = syncer.Page
	BatchInfo        = chord.BatchInfo
	Listing          = chord.Listing
	History          = chord.History
	Source           = syncer.Source
	Replica          = syncer.Replica
	FlushOptions     = syncer.FlushOptions
	FlushScheduler   = syncer.FlushScheduler
	SyncState        = chord.SyncState
	Column           = syncer.Column
	Schema           = syncer.Schema
	Row              = syncer.Row
	Outbox           = syncer.Outbox
	SnapshotExporter = syncer.SnapshotExporter
	BatchWriter      = syncer.BatchWriter
	StateStore       = syncer.StateStore
	Uploader         = syncer.Uploader
	UploadResult     = syncer.UploadResult
)

const (
	SyncProtocol = chord.SyncProtocol
)

var (
	ErrSessionGone        = syncer.ErrSessionGone
	ErrNoTarget           = syncer.ErrNoTarget
	ErrInvalidTarget      = syncer.ErrInvalidTarget
	ErrHistoryUnavailable = chord.ErrHistoryUnavailable
	ErrConflict           = syncer.ErrConflict
	ErrOutboxUnavailable  = syncer.ErrOutboxUnavailable
)

// StartBackup schedules the initial upload at the urgent delay. Keep ctx alive
// until Close finishes, or call Stop to leave outstanding changes for later.
func StartBackup(ctx context.Context, opts BackupOptions) (*Backup, error) {
	return syncer.StartBackup(ctx, opts)
}

// EncodeBatch writes the v2 envelope as gzip-compressed JSON lines. The caller
// must discard partial output on any failure, including a failed final flush.
func EncodeBatch(ctx context.Context, w io.Writer, commits iter.Seq[Commit]) error {
	return syncer.EncodeBatch(ctx, w, commits)
}

// DecodeBatch validates envelopes incrementally. A visitor can be called
// before the gzip checksum is known. Publish its work only on success.
func DecodeBatch(ctx context.Context, r io.Reader, visit func(Commit) error) error {
	return syncer.DecodeBatch(ctx, r, visit)
}

func OpenDirectory(path string) (*Directory, error) {
	return folder.OpenDirectory(path)
}

func NewFlushScheduler(opts FlushOptions) (*FlushScheduler, error) {
	return syncer.NewFlushScheduler(opts)
}

func EncodeSnapshot(ctx context.Context, w io.Writer, parts iter.Seq[json.RawMessage]) error {
	return syncer.EncodeSnapshot(ctx, w, parts)
}

func DecodeSnapshot(ctx context.Context, r io.Reader, visit func(json.RawMessage) error) error {
	return syncer.DecodeSnapshot(ctx, r, visit)
}
