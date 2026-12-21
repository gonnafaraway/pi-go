package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestToolSelectionLayers(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	if err := os.Mkdir(".pi", 0o700); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string]string{"settings.json": `{"defaultProvider":"ollama","defaultTools":["read","find"]}`, filepath.Join(".pi", "settings.json"): `{"defaultTools":["-read","+ls"]}`} {
		if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for flags, want := range map[string]string{"+grep,-ls": "find,grep", "-ls,+ls": "find,ls", "r*,ls": "r*,ls", "": ""} {
		o, err := Parse([]string{"--approve", "--tools", flags}, io.Discard)
		if err != nil || o.Tools != want {
			t.Fatal(flags, o.Tools, err)
		}
	}
	for _, bad := range []string{"read,-bash", "+re*", "+"} {
		if _, err := Parse([]string{"--tools", bad}, io.Discard); err == nil {
			t.Fatal(bad)
		}
	}
}
