package tools

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Exercise the scanner and formatter without directory traversal or Git startup.
func BenchmarkGrepSparse(b *testing.B) {
	file := filepath.Join(b.TempDir(), "example.log")
	data := strings.Repeat("ordinary line without the marker 0123456789ABCDEF\n", 100000) + "needle\n"
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		b.Fatal(err)
	}
	re := regexp.MustCompile("needle")
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		var out output
		a := args{Limit: 100}
		if err := grep(b.Context(), file, "example.log", re, &out, &a); err != nil {
			b.Fatal(err)
		}
		if out.String() != "example.log:100001: needle\n" {
			b.Fatal(out.String())
		}
	}
}
