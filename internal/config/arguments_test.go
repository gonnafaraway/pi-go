package config

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInterleavedResources(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("PI_OFFLINE", "1")
	t.Setenv("PI_MODEL", "")
	t.Setenv("PI_BASE_URL", "")
	for path, text := range map[string]string{"APPEND_SYSTEM.md": "ignored", "base.md": "\ufeffbase", "extra.md": "first"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o, err := Parse(
		[]string{
			"task",
			"-p",
			"--provider",
			"ollama",
			"--system-prompt",
			"base.md",
			"--append-system-prompt",
			"extra.md",
			"--append-system-prompt=second",
			"-nc",
			"-ns",
			"-np",
			"-nbt",
			"-xt",
			"edit",
			"--theme",
			"theme-file",
			"--theme",
			"themes",
			"--skill",
			"a",
			"--skill",
			"b",
			"--prompt-template",
			"c",
			"--prompt-template",
			"d",
			"--",
			"--model",
			"-v",
		},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	if o.Prompt != "task --model -v" || o.Tools != "" || o.Exclude != "edit" || !o.NoContext || !o.Print ||
		!o.Offline ||
		o.Version {
		t.Fatal("flags or literal tail misparsed", o.Prompt, o.Tools)
	}
	if o.System != "base" || o.Append != "first\n\nsecond" {
		t.Fatal(o.System, o.Append)
	}
	if !slices.Equal(filepath.SplitList(o.Skills), []string{"a", "b"}) ||
		!slices.Equal(filepath.SplitList(o.Prompts), []string{"c", "d"}) ||
		!slices.Equal(o.ThemePaths, []string{"theme-file", "themes"}) {
		t.Fatal(o.Skills, o.Prompts, o.ThemePaths)
	}
	if _, err = Parse([]string{"prompt", "--model"}, io.Discard); err == nil {
		t.Fatal("missing option value accepted")
	}
}
