package session

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTransferBranch(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.jsonl")
	raw := []byte(`{"type":"session","version":3,"cwd":"/original","id":"abc"}
{"type":"custom","id":"one","parentId":null,"extra":{"note":"preserve"}}
{"type":"custom","id":"two","parentId":"one","excluded":true}
{"type":"custom","id":"three","parentId":"one","extra":9007199254740993}
`)
	if err := os.WriteFile(input, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := Load(input)
	if err != nil {
		t.Fatal(err)
	}
	path, err := log.ExportBranch(filepath.Join(dir, "nested", "branch.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = log.ExportBranch(path); err == nil {
		t.Fatal("overwrote export")
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("preserve")) || !bytes.Contains(data, []byte("9007199254740993")) ||
		bytes.Contains(data, []byte("excluded")) ||
		bytes.Count(data, []byte("\n")) != 3 {
		t.Fatalf("%s %v", data, err)
	}
	target := t.TempDir()
	for _, disabled := range []bool{true, false} {
		imported, err := Import(t.Context(), target, path, disabled)
		if err != nil {
			t.Fatal(err)
		}
		if imported.ID != "abc" || imported.cwd != "/original" || len(imported.entries) != 2 ||
			(imported.Path == "") != disabled {
			t.Fatal(imported)
		}
		if err = imported.Rename("changed"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = Import(t.Context(), target, path, false); err == nil {
		t.Fatal("accepted duplicate session ID")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatal("source changed", err)
	}
}
