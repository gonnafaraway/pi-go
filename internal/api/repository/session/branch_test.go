package session

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestForkAndExport(t *testing.T) {
	dir := t.TempDir()
	log, _, err := Open(dir, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = log.Rename("Review <script>"); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"<script>alert(1)</script>", "ok", "next"} {
		role := "user"
		if i == 1 {
			role = "assistant"
		}
		if err = log.Append(agent.Message{Role: role, Content: agent.Text(text)}); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	fork, text, err := reopened.Fork(*reopened.Leaf(), false)
	if err != nil || text != "next" || len(fork.History()) != 2 || fork.ID == log.ID {
		t.Fatalf("fork %q: %v", text, err)
	}
	if len(log.History()) != 3 || len(fork.Tree()) != 1 {
		t.Fatal("incorrect branch")
	}
	cloned, _, err := fork.Fork("", true)
	if err != nil || cloned.Name != log.Name {
		t.Fatalf("clone %v", err)
	}
	path, err := cloned.Export(filepath.Join(dir, "view.html"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("<script>")) || !bytes.Contains(data, []byte("&lt;script&gt;")) {
		t.Fatalf("unsafe export: %s %v", data, err)
	}
	if _, err = cloned.Export(path); err == nil {
		t.Fatal("overwrote existing file")
	}
}

func TestBranchedHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.jsonl")
	raw := `{"type":"session","version":3,"id":"s","cwd":"."}
{"type":"message","id":"a","parentId":null,"message":{"role":"user","content":[{"type":"text","text":"old"}]}}
{"type":"message","id":"b","parentId":"a","message":{"role":"assistant","content":[{"type":"text","text":"other branch"}]}}
{"type":"message","id":"c","parentId":"a","message":{"role":"assistant","content":[{"type":"text","text":"keep"}]}}
{"type":"compaction","id":"d","parentId":"c","summary":"summary","firstKeptEntryId":"c"}
`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := l.History()
	if len(h) != 2 || Text(h[1]) != "keep" || len(l.Tree()[0].Children) != 2 {
		t.Fatal(h)
	}
	tail, err := l.Entries("c")
	if err != nil || len(tail) != 1 || tail[0].ID != "d" {
		t.Fatal(tail, err)
	}
	if _, err = l.Entries("missing"); err == nil {
		t.Fatal("missing cursor accepted")
	}
}
