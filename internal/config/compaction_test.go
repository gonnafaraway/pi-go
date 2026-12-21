package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestModelLimits(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	if err := os.Mkdir(".pi", 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(root, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(
		dir,
		`{"modelThinkingLevels":{"ollama/demo":"high"},"compaction":{"reserveTokens":100,"modelOverrides":{"ollama/demo":{"reserveTokens":20,"keepRecentTokens":10}}}}`,
	)
	write(".pi", `{"compaction":{"keepRecentTokens":80,"modelOverrides":{"ollama/demo":{"keepRecentTokens":0}}}}`)
	args := []string{"--agent-dir", dir, "--approve", "--provider", "ollama", "--model", "demo"}
	o, err := Parse(args, io.Discard)
	if err != nil || o.Thinking != "high" || o.ReserveTokens != 20 || o.KeepTokens != 0 {
		t.Fatal(err, o.Thinking, o.ReserveTokens, o.KeepTokens)
	}
	if a, b := o.CompactionTokens("ollama", "other"); a != 100 || b != 80 {
		t.Fatal(a, b)
	}
	o, err = Parse(append(args, "--thinking", "off"), io.Discard)
	if err != nil || o.Thinking != "off" {
		t.Fatal(o.Thinking, err)
	}
	write(".pi", `{"compaction":{"modelOverrides":{"ollama/demo":{"reserveTokens":-1}}}}`)
	if _, err = Parse(args, io.Discard); err == nil {
		t.Fatal("negative reserve accepted")
	}
}

func TestDefaultLimits(t *testing.T) {
	if a, b := (Options{}).CompactionTokens("any", "model"); a != 16384 || b != 20000 {
		t.Fatal(a, b)
	}
}
