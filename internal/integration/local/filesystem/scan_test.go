package filesystem

import (
	"bytes"
	"context"
	"errors"
	"syscall"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/execution"
)

func TestLineScan(t *testing.T) {
	data := []byte{0xef, 0xbb, 0xbf, 0x61, 0x0a, 0xe2, 0x82, 0x0a, 0x0a, 0xef, 0xbb, 0xbf, 0x62, 0x0a, 0xc3, 0xa9}
	end := uint64(3)
	for _, tc := range []struct {
		start uint64
		end   *uint64
		want  execution.LineScan
	}{
		{0, nil, execution.LineScan{Newlines: 4, Start: 0, End: 16, FirstLineEnd: 4, LastLineStart: 14, SelectedBytes: 14, FirstLineBytes: 1}},
		{1, &end, execution.LineScan{Newlines: 4, Start: 5, End: 8, FirstLineEnd: 7, LastLineStart: 8, SelectedBytes: 4, FirstLineBytes: 3}},
		{9, nil, execution.LineScan{Newlines: 4, Start: 16, End: 16, FirstLineEnd: 16, LastLineStart: 16, SelectedBytes: 0, FirstLineBytes: 0}},
		{3, nil, execution.LineScan{Newlines: 4, Start: 9, End: 16, FirstLineEnd: 13, LastLineStart: 14, SelectedBytes: 7, FirstLineBytes: 4}},
	} {
		got, err := ScanLines(t.Context(), bytes.NewReader(data), tc.start, tc.end)
		if err != nil || got != tc.want {
			t.Fatal(got, tc.want, err)
		}
	}
	if _, err := ScanLines(t.Context(), bytes.NewReader(data), 3, &end); !errors.Is(err, syscall.EINVAL) {
		t.Fatal(err)
	}
}

func TestLargeLineScan(t *testing.T) {
	data := append(bytes.Repeat([]byte("x"), (128<<10)-1), []byte("😀\r\n")...)
	got, err := ScanLines(t.Context(), bytes.NewReader(data), 0, nil)
	if err != nil || got.End != int64(len(data)) || got.SelectedBytes != got.End || got.FirstLineBytes != got.End-1 ||
		got.LastLineStart != got.End {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = ScanLines(ctx, bytes.NewReader(data), 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
