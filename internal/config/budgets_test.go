package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestThinkingBudgetLayers(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	if err := os.Mkdir(".pi", 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(root, budgets string) {
		t.Helper()
		raw := []byte(`{"thinkingBudgets":` + budgets + "}")
		if err := os.WriteFile(filepath.Join(root, "settings.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(dir, `{"low":2000,"high":8000}`)
	write(".pi", `{"high":6000,"medium":0}`)
	args := []string{"--agent-dir", dir, "--provider", "ollama", "--model", "demo"}
	opts, err := Parse(append(args, "--approve"), io.Discard)
	if err != nil || opts.ThinkingBudgets.Budget("low", 0) != 2000 || opts.ThinkingBudgets.Budget("max", 0) != 6000 ||
		opts.ThinkingBudgets.Budget("medium", 0) != 0 {
		t.Fatal(opts.ThinkingBudgets, err)
	}
	opts, err = Parse(append(args, "--no-approve"), io.Discard)
	if err != nil || opts.ThinkingBudgets.Budget("high", 0) != 8000 ||
		opts.ThinkingBudgets.Budget("medium", 0) != 8192 {
		t.Fatal(opts.ThinkingBudgets, err)
	}
	for _, bad := range []string{`{"unknown":5}`, `{"low":-10}`, `{"low":0.5}`, `{"high":9007199254740992}`} {
		write(".pi", bad)
		if _, err := Parse(append(args, "--approve"), io.Discard); err == nil {
			t.Error("accepted", bad)
		}
	}
}
