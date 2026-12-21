package replica

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
	folder "github.com/gonnafaraway/pi-go/internal/api/repository/chord"
)

func TestBackupConflictSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	remote, _ := testDirectory(t)
	local, root := testDirectory(t)
	const id = "session"
	storeFixture(t, remote, id)
	before, err := remote.List(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	source := snapshotOutbox{
		sampleOutbox: sampleOutbox{Last: 1, Trimmed: 1},
		snapshot:     bytes.NewReader(readFixture(t, "snapshot")),
	}
	var states []BackupStatus
	opts := BackupOptions{
		ID: id, Device: "laptop", Local: local, Remote: remote, Source: &source, Urgent: time.Hour,
		Report: func(s BackupStatus) { states = append(states, s) },
	}
	first, err := StartBackup(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	copyID, err := local.LoadCopy(ctx, id)
	if err != nil || len(copyID) != 8 {
		t.Fatal(copyID, err)
	}
	name := id + "." + copyID
	raw, err := os.ReadFile(filepath.Join(root, id+".copy"))
	if err != nil {
		t.Fatal(err)
	}
	var p chord.CopyPointer
	if json.Unmarshal(raw, &p) != nil || p.Copy != copyID || p.CopyOf != id {
		t.Fatal(string(raw))
	}
	if _, err := time.Parse(time.RFC3339Nano, p.At); err != nil {
		t.Fatal(err)
	}
	meta, err := remote.GetMeta(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	var desc map[string]string
	want := map[string]string{"copyOf": id, "from": "laptop", "reason": "diverged", "at": p.At}
	if json.Unmarshal(meta, &desc) != nil || !reflect.DeepEqual(desc, want) {
		t.Fatal(string(meta))
	}
	if len(states) != 2 || states[1].Kind != "synced" || states[1].ID != name || states[1].SyncedHead != 1 {
		t.Fatal(states)
	}

	source.Last = 3
	err = DecodeBatch(ctx, bytes.NewReader(readFixture(t, "batch")), func(c Commit) error {
		source.Commits = append(source.Commits, c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Reopen the bookmarks from disk, leaving no in-memory state from the run.
	reopened, err := folder.OpenDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	opts.Local = reopened
	next, err := StartBackup(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.UploadNow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := next.Stop(); err != nil {
		t.Fatal(err)
	}
	if len(states) != 4 || states[3].ID != name || states[3].SyncedHead != 3 || source.Trimmed != 3 {
		t.Fatal(states)
	}
	sessions, err := remote.Sessions(ctx)
	if err != nil || len(sessions) != 2 {
		t.Fatal(sessions, err)
	}
	after, err := remote.List(ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(before, after, err)
	}
	var restored Replica
	if err := restored.Pull(ctx, remote, name); err != nil {
		t.Fatal(err)
	}
	checkPulledDocument(t, &restored)
}

type testBackupRemote struct {
	BackupRemote
	attempts int
	err      error
	result   chord.PutResult
}

func (r *testBackupRemote) PutBatch(context.Context, string, chord.BatchInfo, io.Reader) (chord.PutResult, error) {
	r.attempts++
	return r.result, r.err
}

func TestBackupTerminalOutcomes(t *testing.T) {
	for _, c := range []struct {
		reason string
		err    error
		result chord.PutResult
	}{
		{"invalid_target", ErrInvalidTarget, chord.PutResult{}},
		{"refused", nil, chord.PutResult{Type: "refused", Reason: "unsupported_format"}},
		{"deleted", ErrSessionGone, chord.PutResult{}},
		{"diverged", nil, chord.PutResult{Type: "exists", To: 3, Device: "other"}},
	} {
		t.Run(c.reason, func(t *testing.T) {
			ctx := t.Context()
			local, _ := testDirectory(t)
			if err := local.SaveCopy(ctx, chord.CopyPointer{CopyOf: "s", Copy: "12345678"}); err != nil {
				t.Fatal(err)
			}
			remote := &testBackupRemote{err: c.err, result: c.result}
			source := uploadCases()[1].sampleOutbox
			var states []BackupStatus
			b, err := StartBackup(ctx, BackupOptions{
				ID: "s", Device: "go", Remote: remote, Local: local, Source: &source, Urgent: time.Hour,
				Report: func(status BackupStatus) { states = append(states, status) },
			})
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := b.UploadNow(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
			if remote.attempts != 1 || source.Trimmed != 0 {
				t.Fatal(remote.attempts, source.Trimmed)
			}
			if c.reason == "deleted" {
				if len(states) != 1 || states[0].Kind != "uploading" {
					t.Fatal(states)
				}
			} else if len(states) != 2 || states[1].Reason != c.reason || states[1].Kind != "stopped" {
				t.Fatal(states)
			}
		})
	}
}

func TestBackupResetRestartsOnce(t *testing.T) {
	ctx := t.Context()
	local, _ := testDirectory(t)
	if err := local.SaveState(ctx, "s", chord.SyncState{SyncedHead: 1}); err != nil {
		t.Fatal(err)
	}
	source := uploadCases()[1].sampleOutbox
	var zero int64
	remote := &testBackupRemote{result: chord.PutResult{Type: "not_head", Head: &zero}}
	b, err := StartBackup(
		ctx,
		BackupOptions{ID: "s", Device: "go", Remote: remote, Local: local, Source: &source, Urgent: time.Hour},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.UploadNow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil || remote.attempts != 2 || source.Trimmed != 0 {
		t.Fatal(remote.attempts, err)
	}
	saved, err := local.LoadState(ctx, "s")
	if err != nil || saved.SyncedHead != 0 {
		t.Fatal(saved, err)
	}
}

type rejectedCopy struct{ BackupRemote }

func (rejectedCopy) PutMeta(context.Context, string, map[string]any) error { return errInterrupted }

func TestBackupDescriptionFailureDoesNotRedirect(t *testing.T) {
	ctx := t.Context()
	remote, _ := testDirectory(t)
	local, _ := testDirectory(t)
	storeFixture(t, remote, "s")
	source := uploadCases()[1].sampleOutbox
	b, err := StartBackup(
		ctx,
		BackupOptions{
			ID:     "s",
			Device: "second",
			Source: &source,
			Local:  local,
			Remote: rejectedCopy{remote},
			Urgent: time.Hour,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); !errors.Is(err, errInterrupted) {
		t.Fatal(err)
	}
	suffix, err := local.LoadCopy(ctx, "s")
	if err != nil || suffix != "" || source.Trimmed != 0 {
		t.Fatal(err, suffix, source.Trimmed)
	}
}

func TestBackupStartupAndRetry(t *testing.T) {
	ctx := t.Context()
	local, _ := testDirectory(t)
	source := uploadCases()[1].sampleOutbox
	remote := &testBackupRemote{err: ErrNoTarget}
	paused := make(chan struct{})
	var states []string
	b, err := StartBackup(ctx, BackupOptions{
		ID: "s", Device: "go", Remote: remote, Local: local, Source: &source, Urgent: time.Millisecond,
		Report: func(s BackupStatus) {
			states = append(states, s.Kind)
			if s.Kind == "paused" {
				remote.err = nil
				remote.result = chord.PutResult{Type: "created"}
				close(paused)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-paused:
	case <-time.After(3 * time.Second):
		t.Fatal("missing initial upload")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(states, []string{"uploading", "paused", "uploading", "synced"}) || source.Trimmed != 3 {
		t.Fatal(states)
	}
}
