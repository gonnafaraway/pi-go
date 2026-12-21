package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReasoningDefaultsAndOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	models := `{"providers":{"custom":{"api":"openai-completions","apiKey":"test","baseUrl":"http://127.0.0.1:8080/v1","models":[{"id":"reason","reasoning":true},{"id":"plain","reasoning":false}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, settings, flag, want string }{
		{"reason", "{}", "", "medium"},
		{"plain", "{}", "", "off"},
		{"reason", `{"defaultThinkingLevel":"low"}`, "", "low"},
		{"reason", `{"defaultThinkingLevel":"low"}`, "off", "off"},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		args := []string{"--offline", "--agent-dir", dir, "--provider", "custom", "--model", tc.id}
		if tc.flag != "" {
			args = append(args, "--thinking", tc.flag)
		}
		o, err := Parse(args, io.Discard)
		if err != nil || o.Thinking != tc.want {
			t.Fatalf("%+v: thinking=%q error=%v", tc, o.Thinking, err)
		}
	}
}
