package replica

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

type BackupRemote interface {
	BatchWriter
	PutMeta(ctx context.Context, id string, meta map[string]any) error
}

type Bookmarks interface {
	StateStore
	DeleteState(ctx context.Context, id string) error
	LoadCopy(ctx context.Context, id string) (string, error)
	SaveCopy(ctx context.Context, pointer chord.CopyPointer) error
}

type BackupStatus struct {
	ID         string
	Kind       string
	Reason     string
	SyncedHead int64
	Err        error
}

type BackupOptions struct {
	ID       string
	Device   string
	Source   Outbox
	Local    Bookmarks
	Remote   BackupRemote
	Report   func(BackupStatus)
	Interval time.Duration
	Urgent   time.Duration
}

// Backup serializes manual and scheduled uploads for one session and target.
// The report callback runs on the upload path and must not wait on the backup.
type Backup struct {
	opts      BackupOptions
	scheduler *FlushScheduler
	gate      chan struct{}
	stopped   atomic.Bool
	closing   atomic.Bool
}

var (
	ErrSessionGone   = errors.New("backup session was deleted")
	ErrNoTarget      = errors.New("no backup target selected")
	ErrInvalidTarget = errors.New("invalid backup target")
)

// StartBackup schedules the initial upload at the urgent delay. Keep ctx alive
// until Close finishes, or call Stop to leave outstanding changes for later.
func StartBackup(ctx context.Context, opts BackupOptions) (*Backup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := chord.CheckID(opts.ID); err != nil {
		return nil, err
	}
	if opts.Device == "" || opts.Source == nil || opts.Local == nil || opts.Remote == nil {
		return nil, errors.New("incomplete backup configuration")
	}
	b := &Backup{opts: opts, gate: make(chan struct{}, 1)}
	scheduler, err := NewFlushScheduler(FlushOptions{
		Interval: opts.Interval, Urgent: opts.Urgent,
		Flush: func() error { return b.flush(ctx, false) },
	})
	if err != nil {
		return nil, err
	}
	b.scheduler = scheduler
	scheduler.Notify(true)
	return b, nil
}

func (b *Backup) Committed(urgent bool) {
	if !b.stopped.Load() {
		b.scheduler.Notify(urgent)
	}
}

// UploadNow waits for any earlier attempt and reports this attempt's status.
func (b *Backup) UploadNow(ctx context.Context) error { return b.flush(ctx, true) }

// Close attempts one last upload and waits for work in progress.
func (b *Backup) Close() error {
	b.closing.Store(true)
	return b.scheduler.Close()
}

// Stop waits for work in progress without starting a final upload.
func (b *Backup) Stop() error {
	b.stopped.Store(true)
	return b.Close()
}

func (b *Backup) flush(ctx context.Context, manual bool) error {
	if manual {
		select {
		case b.gate <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
	} else {
		b.gate <- struct{}{}
	}
	defer func() { <-b.gate }()
	if b.stopped.Load() || manual && b.closing.Load() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		if !manual && !b.closing.Load() {
			b.stopped.Store(true)
			return nil
		}
		return err
	}
	err := b.upload(ctx)
	if err == nil {
		return nil
	}
	status := BackupStatus{ID: b.opts.ID, Kind: "retrying", Err: err}
	switch {
	case errors.Is(err, ErrSessionGone):
		b.stopped.Store(true)
		return nil
	case errors.Is(err, ErrInvalidTarget):
		b.stopped.Store(true)
		status.Kind, status.Reason = "stopped", "invalid_target"
	case errors.Is(err, ErrNoTarget):
		status.Kind, status.Reason = "paused", "no_target"
	}
	b.report(status)
	if b.stopped.Load() {
		return nil
	}
	return err
}

func (b *Backup) report(status BackupStatus) {
	if b.opts.Report != nil {
		b.opts.Report(status)
	}
}

func (b *Backup) upload(ctx context.Context) error {
	opts := b.opts
	suffix, err := opts.Local.LoadCopy(ctx, opts.ID)
	if err != nil {
		return err
	}
	name := opts.ID
	if suffix != "" {
		if !chord.ValidCopyID(suffix) {
			return errors.New("invalid stored copy ID")
		}
		name += "." + suffix
	}
	saved, err := opts.Local.LoadState(ctx, name)
	if err != nil {
		return err
	}
	b.report(BackupStatus{ID: name, Kind: "uploading", SyncedHead: saved.SyncedHead})
	uploader := Uploader{Device: opts.Device, Remote: opts.Remote, Local: opts.Local}
	result, err := uploader.Upload(ctx, name, opts.Source)
	if err != nil {
		return err
	}

	// Allow a single restart if the remote was reset while this copy was offline.
	if result.Type == "remote_empty" {
		if err := opts.Local.DeleteState(ctx, name); err != nil {
			return err
		}
		result, err = uploader.Upload(ctx, name, opts.Source)
		if err != nil {
			return err
		}
	}
	// Preserve both histories. Never redirect a copy to a chain of more copies.
	if result.Type == "diverged" && name == opts.ID {
		name, err = b.createCopy(ctx)
		if err != nil {
			return err
		}
		result, err = uploader.Upload(ctx, name, opts.Source)
		if err != nil {
			return err
		}
	}
	saved, err = opts.Local.LoadState(ctx, name)
	if err != nil {
		return err
	}
	status := BackupStatus{ID: name, Kind: "synced", SyncedHead: saved.SyncedHead}
	switch result.Type {
	case "idle", "uploaded":
	case "behind", "refused", "remote_empty", "diverged":
		b.stopped.Store(true)
		status.Kind, status.Reason = "stopped", result.Type
		if result.Type == "remote_empty" {
			status.Reason = "diverged"
		}
		if result.Type == "refused" {
			status.Err = errors.New(result.Reason)
		}
	default:
		return errors.New("unexpected backup result")
	}
	b.report(status)
	return nil
}
