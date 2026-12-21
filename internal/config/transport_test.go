package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCodexTransportSetting(t *testing.T) {
	for fields, want := range map[string]string{
		"":                                      "auto",
		`"websockets":false`:                    "sse",
		`"websockets":true`:                     "websocket",
		`"websockets":false,"transport":"auto"`: "auto",
		`"transport":"websocket-cached"`:        "websocket-cached",
		`"transport":"websocket"`:               "websocket",
		`"transport":"sse"`:                     "sse",
		`"transport":"unknown"`:                 "",
	} {
		dir := t.TempDir()
		body := fmt.Sprintf("{%s}", fields)
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		o, err := Parse([]string{"--agent-dir", dir, "--no-approve", "--model", "openai/chat-latest"}, io.Discard)
		if want == "" {
			if err == nil {
				t.Fatal("invalid transport accepted")
			}
			continue
		}
		if err != nil || o.Transport != want {
			t.Fatal(fields, o.Transport, err)
		}
	}
}
