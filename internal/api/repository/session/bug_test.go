package session

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBugReport(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "in.jsonl")
	raw := []byte(`{"type":"session","version":3,"cwd":"/private/path","id":"abc"}
{"type":"message","id":"one","parentId":null,"message":{"role":"user","content":[{"type":"text","text":"private prompt"}]}}
{"type":"message","id":"two","parentId":"one","message":{"role":"assistant","content":[],"stopReason":"stop","other":"private sibling"}}
{"type":"message","id":"three","parentId":"one","timestamp":"2026-01-01","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"private provider response"}}
`)
	if err := os.WriteFile(input, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := Load(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, include := range []bool{false, true} {
		path, err := log.ExportBugReport(dir, BugReport{Hint: " issue ", IncludeSession: include, Model: "test"})
		if err != nil {
			t.Fatal(err)
		}
		archive, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = archive.Close() }()
		meta, err := fs.ReadFile(archive, "report.json")
		if err != nil || bytes.Contains(meta, []byte("private")) {
			t.Fatal(string(meta), err)
		}
		var report struct {
			Hint    string
			Session struct{ Included bool }
			ID      string
		}
		if err := json.Unmarshal(
			meta,
			&report,
		); err != nil || report.Hint != "issue" ||
			report.Session.Included != include ||
			filepath.Base(path) != "pi-bug-report-"+report.ID+".zip" {
			t.Fatal(report, err)
		}
		data, err := fs.ReadFile(archive, "diagnostics.json")
		if err != nil || bytes.Contains(data, []byte("private")) {
			t.Fatal(string(data), err)
		}
		var d diagnostics
		if err := json.Unmarshal(data, &d); err != nil || d.AssistantMessageCount != 2 || len(d.Assistant) != 1 ||
			d.Assistant[0].EntryID != "three" {
			t.Fatal(d, err)
		}
		branch, err := fs.ReadFile(archive, "session.jsonl")
		if !include {
			if !errors.Is(err, fs.ErrNotExist) || len(archive.File) != 2 {
				t.Fatal("unexpected session in report", err)
			}
			continue
		}
		if err != nil || !strings.Contains(string(branch), "private prompt") ||
			strings.Contains(string(branch), "private sibling") {
			t.Fatal(string(branch), err)
		}
	}
}

func TestFailedExportRemovesPartialFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial.zip")
	err := writeExclusive(path, func(io.Writer) error { return io.ErrShortWrite })
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}
