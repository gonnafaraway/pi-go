package replica

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

type sampleOutbox struct {
	Commits []Commit `json:"commits"`
	Last    int64    `json:"head"`
	Trimmed int64    `json:"floor"`
}

func (s *sampleOutbox) Head() int64  { return s.Last }
func (s *sampleOutbox) Floor() int64 { return s.Trimmed }
func (s *sampleOutbox) Read(_ context.Context, after int64, limit int) ([]Commit, error) {
	if after < s.Trimmed {
		return nil, ErrOutboxUnavailable
	}
	start := slices.IndexFunc(s.Commits, func(c Commit) bool { return c.Seq > after })
	if start < 0 {
		return nil, nil
	}
	return s.Commits[start:min(start+limit, len(s.Commits))], nil
}

func (s *sampleOutbox) Trim(_ context.Context, through int64) error {
	if through > s.Last || through <= s.Trimmed {
		return errors.New("invalid trim")
	}
	s.Trimmed = through
	return nil
}

type uploadCase struct {
	sampleOutbox
	Saved chord.SyncState `json:"saved"`
	Reply chord.PutResult `json:"reply"`
}

type uploadReport struct {
	Result  UploadResult
	Saved   chord.SyncState
	Floor   int64
	Batches []string
}

type recordedUpload struct {
	reply   chord.PutResult
	batches []string
}

func (r *recordedUpload) PutBatch(
	_ context.Context,
	_ string,
	_ chord.BatchInfo,
	body io.Reader,
) (chord.PutResult, error) {
	if r.reply.Type == "created" {
		reader, err := gzip.NewReader(body)
		if err != nil {
			return chord.PutResult{}, err
		}
		raw, err := io.ReadAll(reader)
		if err = errors.Join(err, reader.Close()); err != nil {
			return chord.PutResult{}, err
		}
		r.batches = append(r.batches, string(raw))
	}
	return r.reply, nil
}

func uploadCases() []uploadCase {
	first := Commit{
		Seq:    1,
		NextID: 2,
		Writes: []json.RawMessage{json.RawMessage(`{"type":"create","text":"<Привет> 🌍"}`)},
	}
	last := Commit{Seq: 3, NextID: 7, Writes: []json.RawMessage{json.RawMessage(`{"change":"мир & world 😀"}`)}}
	out := sampleOutbox{Last: 3, Commits: []Commit{first, last}}
	start := chord.SyncState{SyncedHead: 1}
	var zero int64
	high := int64(5)
	created := chord.PutResult{Type: "created"}
	return []uploadCase{
		{sampleOutbox{Commits: []Commit{}}, chord.SyncState{}, created},
		{out, chord.SyncState{}, created},
		{out, start, created},
		{out, start, chord.PutResult{Type: "exists", To: 3, Device: "go"}},
		{out, start, chord.PutResult{Type: "exists", To: 3, Device: "pi"}},
		{out, start, chord.PutResult{Type: "not_head", Head: &zero}},
		{out, start, chord.PutResult{Type: "not_head", Head: &high}},
		{out, start, chord.PutResult{Type: "refused", Reason: "next_id_regression"}},
		{out, chord.SyncState{SyncedHead: 5}, created},
		{out, chord.SyncState{SyncedHead: 1, SyncedHash: "different"}, created},
		{out, chord.SyncState{SyncedHead: 1, Pulling: &high}, created},
		{out, start, chord.PutResult{Type: "exists", To: 5, Device: "go"}},
		{out, chord.SyncState{}, chord.PutResult{Type: "exists", To: 3, Device: "pi"}},
		{out, chord.SyncState{SyncedHead: 3}, created},
	}
}

func TestUploadAgainstPi(t *testing.T) {
	checkout := os.Getenv("PI_TEST_PI_SOURCE")
	if checkout == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	ctx := t.Context()
	cases := uploadCases()
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join("..", "..", "..", "..", "benchmarks", "chord-upload.mjs")
	cmd := exec.CommandContext(ctx, "node", "--no-warnings", "--experimental-strip-types", script, checkout)
	cmd.Stdin = bytes.NewReader(input)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var reports []uploadReport
	if err := json.Unmarshal(raw, &reports); err != nil || len(reports) != len(cases) {
		t.Fatal(err, len(reports))
	}
	for i, c := range cases {
		local, _ := testDirectory(t)
		if err := local.SaveState(ctx, "test", c.Saved); err != nil {
			t.Fatal(err)
		}
		remote := recordedUpload{reply: c.Reply, batches: []string{}}
		u := Uploader{Device: "go", Remote: &remote, Local: local}
		result, err := u.Upload(ctx, "test", &c.sampleOutbox)
		if err != nil {
			t.Fatal(i, err)
		}
		saved, err := local.LoadState(ctx, "test")
		if err != nil {
			t.Fatal(err)
		}
		got := uploadReport{result, saved, c.Trimmed, remote.batches}
		if !reflect.DeepEqual(got, reports[i]) {
			t.Errorf("case %d: got %+v, Pi returned %+v", i, got, reports[i])
		}
	}
}

type interruptedState struct{ StateStore }

var errInterrupted = errors.New("interrupted after remote write")

func (interruptedState) SaveState(context.Context, string, chord.SyncState) error {
	return errInterrupted
}

func TestResumeUploadAfterRemoteWrite(t *testing.T) {
	ctx := t.Context()
	remote, _ := testDirectory(t)
	local, _ := testDirectory(t)
	const id = "replay"
	source := sampleOutbox{Last: 3, Trimmed: 1}
	err := DecodeBatch(ctx, bytes.NewReader(readFixture(t, "batch")), func(c Commit) error {
		source.Commits = append(source.Commits, c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := remote.PutBatch(
		ctx,
		id,
		chord.BatchInfo{To: 1, Archive: true, Device: "go"},
		bytes.NewReader(readFixture(t, "snapshot")),
	)
	if err != nil || result.Type != "created" {
		t.Fatal(result, err)
	}
	if err := local.SaveState(ctx, id, chord.SyncState{SyncedHead: 1}); err != nil {
		t.Fatal(err)
	}
	u := Uploader{Device: "go", Remote: remote, Local: interruptedState{local}}
	if _, err := u.Upload(ctx, id, &source); !errors.Is(err, errInterrupted) || source.Trimmed != 1 {
		t.Fatal(err, source.Trimmed)
	}
	u.Local = local
	u.Device = "other"
	conflict, err := u.Upload(ctx, id, &source)
	if err != nil || conflict.Type != "diverged" || conflict.At == nil || *conflict.At != 1 || source.Trimmed != 1 {
		t.Fatal(conflict, err)
	}
	u.Device = "go"
	retry, err := u.Upload(ctx, id, &source)
	if err != nil || retry.Type != "idle" || source.Trimmed != 3 {
		t.Fatal(retry, err)
	}
	saved, err := local.LoadState(ctx, id)
	if err != nil || saved.SyncedHead != 3 || len(saved.SyncedHash) != 64 {
		t.Fatal(saved, err)
	}
	var replica Replica
	if err := replica.Pull(ctx, remote, id); err != nil {
		t.Fatal(err)
	}
	checkPulledDocument(t, &replica)
	source.Trimmed = 1
	source.Commits[len(source.Commits)-1].NextID++
	behind, err := u.Upload(ctx, id, &source)
	if err != nil || behind.Type != "behind" || source.Trimmed != 1 {
		t.Fatal(behind, err)
	}
}

type snapshotOutbox struct {
	sampleOutbox
	snapshot *bytes.Reader
	closed   bool
}

func (s *snapshotOutbox) ExportSnapshot(context.Context) (int64, io.ReadCloser, error) {
	return s.Last, exportReader{s.snapshot, s}, nil
}

type exportReader struct {
	io.Reader
	owner *snapshotOutbox
}

func (s exportReader) Close() error { s.owner.closed = true; return nil }

func TestUploadSnapshot(t *testing.T) {
	ctx := t.Context()
	remote, _ := testDirectory(t)
	local, root := testDirectory(t)
	out := snapshotOutbox{
		sampleOutbox: sampleOutbox{Last: 1, Trimmed: 1},
		snapshot:     bytes.NewReader(readFixture(t, "snapshot")),
	}
	u := Uploader{Device: "go", Remote: remote, Local: local}
	if _, err := u.Upload(ctx, "doc", &out.sampleOutbox); !errors.Is(err, ErrOutboxUnavailable) {
		t.Fatal(err)
	}
	res, err := u.Upload(ctx, "doc", &out)
	if err != nil || res.Type != "uploaded" || !out.closed {
		t.Fatal(res, err, out.closed)
	}
	var r Replica
	if err := r.Pull(ctx, remote, "doc"); err != nil || r.Head() != 1 {
		t.Fatal(r.Head(), err)
	}
	if err := local.DeleteState(ctx, "doc"); err != nil {
		t.Fatal(err)
	}
	out.closed = false
	u.Device = "another"
	res, err = u.Upload(ctx, "doc", &out)
	if err != nil || res.Type != "diverged" || !out.closed {
		t.Fatal(res, err, out.closed)
	}
	for _, bad := range []string{"{", `{"syncedHead":1,"syncedHash":null}`, `{"syncedHead":1,"pulling":null}`, `{"syncedHead":-1}`} {
		if err := os.WriteFile(filepath.Join(root, "doc.json"), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := local.LoadState(ctx, "doc")
		if err != nil || got != (chord.SyncState{}) {
			t.Fatal(got, err)
		}
	}
}

func TestUploadBatchLimit(t *testing.T) {
	// Two non-BMP characters count as four code units, even in UTF-8.
	raw := json.RawMessage(`"` + strings.Repeat("😀", batchUnits/4) + `"`)
	c := Commit{Seq: 1, NextID: 1, Writes: []json.RawMessage{raw}}
	source := sampleOutbox{Last: 2, Commits: []Commit{c, {Seq: 2, NextID: 2, Writes: []json.RawMessage{raw}}}}
	to, err := writeOutbox(t.Context(), &source, 0, io.Discard)
	if err != nil || to != 1 {
		t.Fatal(to, err)
	}
}
