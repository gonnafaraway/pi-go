package replica

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testDirectory(t *testing.T) (*Directory, string) {
	t.Helper()
	root := t.TempDir()
	d, err := OpenDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	return d, root
}

func storeFixture(t *testing.T, d *Directory, id string) {
	t.Helper()
	ctx := t.Context()
	if err := d.PutMeta(ctx, id, map[string]any{"title": "Тест"}); err != nil {
		t.Fatal(err)
	}
	for i, slot := range []BatchInfo{{To: 1, Device: "go", Archive: true}, {After: 1, To: 3, Device: "go"}} {
		data := readFixture(t, []string{"snapshot", "batch"}[i])
		result, err := d.PutBatch(ctx, id, slot, bytes.NewReader(data))
		if err != nil || result.Type != "created" {
			t.Fatal(result, err)
		}
	}
}

func checkPulledDocument(t *testing.T, r *Replica) {
	t.Helper()
	doc, ok := r.Get(1)
	if !ok || r.Head() != 3 || doc.Value.(map[string]any)["text"] != "Hello, мир!" {
		t.Fatal(doc, r.Head())
	}
}

func publishSnapshot(t *testing.T, d *Directory, id string) {
	t.Helper()
	ctx := t.Context()
	if err := d.PutSnapshot(ctx, id, 1, bytes.NewReader(readFixture(t, "snapshot"))); err != nil {
		t.Fatal(err)
	}
	if err := d.FoldBatches(ctx, id, []int64{0}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetBatch(ctx, id, 0); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestDirectoryRoundTrip(t *testing.T) {
	d, root := testDirectory(t)
	ctx := t.Context()
	const id = "my.session-1"
	storeFixture(t, d, id)
	var fresh Replica
	if err := fresh.Pull(ctx, d, id); err != nil {
		t.Fatal(err)
	}
	checkPulledDocument(t, &fresh)
	publishSnapshot(t, d, id)
	var fromSnapshot Replica
	for range 2 {
		if err := fromSnapshot.Pull(ctx, d, id); err != nil {
			t.Fatal(err)
		}
		checkPulledDocument(t, &fromSnapshot)
	}
	// Simulate stopping after the second slot but before its head was committed.
	if err := os.WriteFile(
		filepath.Join(root, id, "head.json"),
		[]byte(`{"head":1,"device":"stale","at":1}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].Head != 3 || rows[0].HeadDevice != "go" || rows[0].HeadAt != 0 {
		t.Fatal(rows, err)
	}
	got, err := d.PutBatch(ctx, id, BatchInfo{After: 4, To: 5, Device: "new"}, nil)
	if err != nil || got.Type != "not_head" || got.Head == nil || *got.Head != 3 {
		t.Fatal(got, err)
	}
	got, err = d.PutBatch(ctx, id, BatchInfo{After: 1, To: 6, Device: "new"}, nil)
	if err != nil || got.Type != "exists" || got.Device != "go" || got.To != 3 {
		t.Fatal(got, err)
	}
	if err := d.DeleteSnapshots(ctx, id, []int64{1}); err != nil {
		t.Fatal(err)
	}
	var missing Replica
	if err := missing.Pull(ctx, d, id); !errors.Is(err, ErrHistoryUnavailable) || missing.Head() != 0 {
		t.Fatal(err)
	}
}

func TestDirectoryAgainstPi(t *testing.T) {
	checkout := os.Getenv("PI_TEST_PI_SOURCE")
	if checkout == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	d, root := testDirectory(t)
	storeFixture(t, d, "from-go")
	publishSnapshot(t, d, "from-go")
	script := filepath.Join("..", "..", "benchmarks", "chord-directory.mjs")
	ctx := t.Context()
	local, stateDir := testDirectory(t)
	if err := local.SaveState(ctx, "from-go", SyncState{SyncedHead: 3, SyncedHash: "sample"}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(
		ctx,
		"node",
		"--no-warnings",
		"--experimental-strip-types",
		script,
		checkout,
		root,
		"testdata", stateDir,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err, stderr.String())
	}
	state, err := local.LoadState(ctx, "from-pi")
	if err != nil || state.SyncedHead != 1 || state.Pulling == nil || *state.Pulling != 3 {
		t.Fatal(state, err)
	}
	var plans []struct {
		Listing  Listing
		From     int64
		Expected History
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 30 {
		t.Fatal(err, len(plans))
	}
	for _, p := range plans {
		got, err := p.Listing.History(p.From)
		if err != nil || !reflect.DeepEqual(got, p.Expected) {
			t.Fatalf("%+v => %+v, %v", p, got, err)
		}
	}
	var r Replica
	if err := r.Pull(ctx, d, "from-pi"); err != nil {
		t.Fatal(err)
	}
	checkPulledDocument(t, &r)
	rows, err := d.Sessions(ctx)
	if err != nil || len(rows) != 2 || rows[1].HeadDevice != "pi" || rows[1].Head != 3 || rows[1].HeadAt == 0 ||
		!strings.Contains(string(rows[1].Meta), "Сессия") {
		t.Fatal(rows, err)
	}
}

type competingImport struct {
	*Directory
	replica  *Replica
	snapshot []byte
}

func (c competingImport) GetBatch(ctx context.Context, id string, after int64) (io.ReadCloser, error) {
	if err := c.replica.Restore(ctx, bytes.NewReader(c.snapshot)); err != nil {
		return nil, err
	}
	return c.Directory.GetBatch(ctx, id, after)
}

func TestPullResumesWithinBatchAndDetectsConcurrentImport(t *testing.T) {
	d, _ := testDirectory(t)
	ctx := t.Context()
	storeFixture(t, d, "resume")
	var r Replica
	snapshot := readFixture(t, "snapshot")
	if err := r.Pull(ctx, competingImport{d, &r, snapshot}, "resume"); !errors.Is(err, ErrConflict) || r.Head() != 1 {
		t.Fatal(err, r.Head())
	}
	var commits []Commit
	err := DecodeBatch(ctx, bytes.NewReader(readFixture(t, "batch")), func(c Commit) error {
		commits = append(commits, c)
		return nil
	})
	if err != nil || len(commits) != 2 {
		t.Fatal(err, commits)
	}
	var first bytes.Buffer
	if err := EncodeBatch(ctx, &first, slices.Values(commits[:1])); err != nil {
		t.Fatal(err)
	}
	if err := r.Apply(ctx, &first, 2); err != nil {
		t.Fatal(err)
	}
	if err := r.Pull(ctx, d, "resume"); err != nil {
		t.Fatal(err)
	}
	checkPulledDocument(t, &r)
}

func TestDirectoryWritersAreIndependent(t *testing.T) {
	d, _ := testDirectory(t)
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

func TestOneWriterWinsPerSlot(t *testing.T) {
	d, _ := testDirectory(t)
	var created, exists atomic.Int32
	ctx := t.Context()
	data := readFixture(t, "snapshot")
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			res, err := d.PutBatch(
				ctx,
				"race",
				BatchInfo{To: 1, Archive: true, Device: fmt.Sprint(i)},
				bytes.NewReader(data),
			)
			switch {
			case err != nil:
				t.Error(err)
			case res.Type == "created":
				created.Add(1)
			case res.Type == "exists":
				exists.Add(1)
			default:
				t.Error(res)
			}
		})
	}
	wg.Wait()
	if created.Load() != 1 || exists.Load() != 15 {
		t.Fatal(created.Load(), exists.Load())
	}
}

func TestDirectoryRejectsInvalidHistory(t *testing.T) {
	d, root := testDirectory(t)
	ctx := t.Context()
	for _, id := range []string{"", "..", ".secret", "a/b", "a\\b", "C:tmp", "session\n"} {
		if err := d.PutMeta(ctx, id, map[string]any{}); err == nil {
			t.Fatal(id)
		}
	}
	for _, batches := range [][]BatchInfo{{{To: 0}}, {{To: 1}, {To: 2}}, {{After: 1, To: 1}}, {{To: maxSafeInteger + 1}}} {
		if _, err := (Listing{Batches: batches}).History(0); err == nil {
			t.Fatal(batches)
		}
	}
	if _, err := OpenDirectory(filepath.Join(root, "unmounted")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := d.PutBatch(
		ctx,
		"broken",
		BatchInfo{To: 1},
		io.MultiReader(strings.NewReader("partial"), failedBody{}),
	); err == nil {
		t.Fatal("failed stream published")
	}
	listing, err := d.List(ctx, "broken")
	if err != nil || len(listing.Batches) != 0 {
		t.Fatal(err, listing)
	}
	left, err := os.ReadDir(filepath.Join(root, "broken", "batches"))
	if err != nil || len(left) != 0 {
		t.Fatal(err, left)
	}
	storeFixture(t, d, "atomic")
	if _, err := d.PutBatch(ctx, "atomic", BatchInfo{After: 3, To: 4}, strings.NewReader("bad gzip")); err != nil {
		t.Fatal(err)
	}
	var r Replica
	if err := r.Pull(ctx, d, "atomic"); err == nil || r.Head() != 0 {
		t.Fatal(err, r.Head())
	}
	if err := r.Restore(ctx, bytes.NewReader(readFixture(t, "snapshot"))); err != nil {
		t.Fatal(err)
	}
	if err := r.Pull(ctx, d, "atomic"); err == nil || r.Head() != 1 {
		t.Fatal(err, r.Head())
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.Pull(cancelCtx, d, "atomic"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type failedBody struct{}

func (failedBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
