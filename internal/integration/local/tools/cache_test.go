package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadCacheRefresh(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("ab\ncd"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	cache := new(readCache)
	for range 2 {
		got, err := cache.read(args{Path: file})
		if got != "ab\ncd" || err != nil {
			t.Fatal(got, err)
		}
	}
	if cache.next != 1 {
		t.Fatal("no hit")
	}
	if err := os.WriteFile(file, []byte("ef\ngh"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	got, err := cache.read(args{Path: file})
	if got != "ef\ngh" || err != nil {
		t.Fatal(got, err)
	}
	got, err = cache.read(args{Path: file, Offset: 2})
	if got != "gh" || err != nil {
		t.Fatal(got, err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.read(args{Path: file}); err == nil {
		t.Fatal("served stale text")
	}
}

func TestSemanticValidation(t *testing.T) {
	s, err := New("bash,read,edit", "")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"bash": `{"command":"   "}`, "read": `{"path":" "}`, "edit": `{"path":"a","oldText":"x","newText":"y","edits":[{"oldText":"a","newText":"b"}]}`} {
		if _, err := s.Execute(t.Context(), name, json.RawMessage(data)); err == nil {
			t.Fatal(name)
		}
	}
}

func BenchmarkRenderedRead(b *testing.B) {
	p := filepath.Join(b.TempDir(), "input")
	if err := os.WriteFile(p, []byte(strings.Repeat("1234567890abcdefghij\n", 1750)), 0o600); err != nil {
		b.Fatal(err)
	}
	for _, cached := range []bool{false, true} {
		b.Run(map[bool]string{true: "cached", false: "uncached"}[cached], func(b *testing.B) {
			var c *readCache
			if cached {
				c = new(readCache)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := c.read(args{Path: p}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
