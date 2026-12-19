package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestLegacyMigration(t *testing.T) {
	for _, src := range []string{
		`{"type":"session","id":"a"}
{"type":"message","message":{"role":"user","content":"start"}}
{"type":"message","message":{"role":"hookMessage","content":"hook"}}
{"type":"compaction","firstKeptEntryIndex":2,"summary":"earlier"}`,
		`{"type":"session","id":"b","version":2}
{"type":"message","id":"a","parentId":null,"message":{"role":"user","content":"start"}}
{"type":"message","id":"b","parentId":"a","message":{"role":"hookMessage","content":"hook"}}`,
	} {
		path := filepath.Join(t.TempDir(), "old.jsonl")
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		log, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		h := log.History()
		if len(h) != 2 || h[1].Role != "user" || Text(h[1]) != "hook" {
			t.Fatal(h)
		}
		if err = log.Append(agent.Message{Role: "user", Content: agent.Text("next")}); err != nil {
			t.Fatal(err)
		}
		original, err := os.ReadFile(path)
		if err != nil || string(original) != src || log.Path == path {
			t.Fatal("legacy file changed")
		}
		fresh, err := Load(log.Path)
		if err != nil || len(fresh.History()) != 3 {
			t.Fatal(err)
		}
	}
}

func TestAppendAfterMissingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"session","id":"a","version":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = log.Rename("name"); err != nil {
		t.Fatal(err)
	}
	fresh, err := Load(path)
	if err != nil || fresh.Name != "name" {
		t.Fatal(err)
	}
}
