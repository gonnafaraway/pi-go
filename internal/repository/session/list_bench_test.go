package session

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkSessionList(b *testing.B) {
	dir := b.TempDir()
	const count = 2048
	f, err := os.Create(filepath.Join(dir, "fixture.jsonl"))
	if err != nil {
		b.Fatal(err)
	}
	w := bufio.NewWriter(f)
	_, _ = fmt.Fprintln(w, `{"type":"session","version":3,"id":"fixture","cwd":"/work"}`)
	payload := strings.Repeat("x", 1024)
	for i := range count {
		parent := "null"
		if i > 0 {
			parent = fmt.Sprintf("%q", fmt.Sprint(i-1))
		}
		_, _ = fmt.Fprintf(
			w,
			`{"type":"message","id":"%d","parentId":%s,"message":{"role":"user","content":[{"type":"text","text":"%s"}]}}`+"\n",
			i,
			parent,
			payload,
		)
	}
	if err := w.Flush(); err != nil {
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		items, err := List(b.Context(), dir)
		if err != nil || len(items) != 1 || items[0].Count != count ||
			len(items[0].Messages) != (len(payload)+1)*count {
			b.Fatal("incomplete index", err)
		}
	}
}
