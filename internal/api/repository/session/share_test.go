package session

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestSharePresentationIsExportOnly(t *testing.T) {
	log := new(Log)
	log.ID = "test"
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("prompt")}); err != nil {
		t.Fatal(err)
	}
	leaf := *log.Leaf()
	path := filepath.Join(t.TempDir(), "copy.jsonl")
	if err := log.ExportShare(path, "system fixture", []agent.Tool{{Name: "read"}}); err != nil {
		t.Fatal(err)
	}
	other, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if *log.Leaf() != leaf || len(log.entries) != 1 || len(other.entries) != 2 {
		t.Fatal("share altered the source log")
	}
	entry := other.entries[1]
	var meta struct {
		SystemPrompt string
		Tools        []agent.Tool
	}
	if entry.CustomType != "pi.share" || entry.Parent == nil || *entry.Parent != leaf ||
		json.Unmarshal(entry.Data, &meta) != nil ||
		meta.SystemPrompt != "system fixture" ||
		len(meta.Tools) != 1 {
		t.Fatal("missing viewer metadata")
	}
}
