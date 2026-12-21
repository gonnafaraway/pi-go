package preferences

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestMergeSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"retry":{"maxRetries":5},"extra":9007199254740993}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, key := range []string{"retry.enabled", "compaction.enabled", "hideThinkingBlock"} {
		wg.Go(func() {
			if err := Set(t.Context(), dir, key, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var obj struct {
		Retry struct {
			MaxRetries int
			Enabled    bool
		}
		Compaction        struct{ Enabled bool }
		HideThinkingBlock bool
		Extra             uint64
	}
	if err = json.Unmarshal(
		raw,
		&obj,
	); err != nil || obj.Retry.MaxRetries != 5 || !obj.Retry.Enabled || !obj.Compaction.Enabled || !obj.HideThinkingBlock ||
		obj.Extra != 9007199254740993 {
		t.Fatal(string(raw), err)
	}
}

func TestPreserveInvalidDocument(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	for _, data := range []string{"", "null", "{", `{"retry":false}`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Set(t.Context(), dir, "retry.enabled", true); err == nil {
			t.Fatal("overwrote", data)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatal(string(got), err)
		}
	}
}
