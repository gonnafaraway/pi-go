package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
)

func TestLocalModelListing(t *testing.T) {
	dir := t.TempDir()
	query := func(term string) string {
		t.Helper()
		var out bytes.Buffer
		o := config.Options{AgentDir: dir, Offline: true, Query: term}
		if err := listModels(t.Context(), o, &out, io.Discard, coding.NewStartup()); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := query("CODER ollama"); !strings.Contains(got, config.Providers()["ollama"].Model) {
		t.Fatal(got)
	}
	profile := `{"providers":{"ollama":{"baseUrl":"http://localhost:11434/v1","api":"openai-completions","models":[{"id":"my-local-model"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := query("ollama"); !strings.Contains(got, "my-local-model") || strings.Contains(got, "qwen2.5-coder") {
		t.Fatal(got)
	}
}
