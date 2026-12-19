package env

import (
	"bytes"
	"context"
	"errors"
	"syscall"
	"testing"
)

func TestLineScan(t *testing.T) {
	data := []byte{0xef, 0xbb, 0xbf, 0x61, 0x0a, 0xe2, 0x82, 0x0a, 0x0a, 0xef, 0xbb, 0xbf, 0x62, 0x0a, 0xc3, 0xa9}
	end := uint64(3)
	for _, tc := range []struct {
		start uint64
		end   *uint64
		want  LineScan
	}{
		{0, nil, LineScan{4, 0, 16, 4, 14, 14, 1}},
		{1, &end, LineScan{4, 5, 8, 7, 8, 4, 3}},
		{9, nil, LineScan{4, 16, 16, 16, 16, 0, 0}},
		{3, nil, LineScan{4, 9, 16, 13, 14, 7, 4}},
	} {
		got, err := scanLines(t.Context(), bytes.NewReader(data), tc.start, tc.end)
		if err != nil || got != tc.want {
			t.Fatal(got, tc.want, err)
		}
	}
	if _, err := scanLines(t.Context(), bytes.NewReader(data), 3, &end); !errors.Is(err, syscall.EINVAL) {
		t.Fatal(err)
	}
}

func TestLargeLineScan(t *testing.T) {
	data := append(bytes.Repeat([]byte("x"), (128<<10)-1), []byte("😀\r\n")...)
	got, err := scanLines(t.Context(), bytes.NewReader(data), 0, nil)
	if err != nil || got.End != int64(len(data)) || got.SelectedBytes != got.End || got.FirstLineBytes != got.End-1 ||
		got.LastLineStart != got.End {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = scanLines(ctx, bytes.NewReader(data), 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
