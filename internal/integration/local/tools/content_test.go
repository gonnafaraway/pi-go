package tools

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestImageRequiresReadPermission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pixel.png")
	encoded := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	arg, err := json.Marshal(map[string]string{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := New("", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = disabled.ExecuteContent(t.Context(), "read", arg); err == nil {
		t.Fatal("read bypassed tool policy")
	}
	set, err := New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := set.ExecuteContent(t.Context(), "read", arg)
	if err != nil || len(blocks) != 2 || blocks[1].Data != encoded || blocks[1].MIMEType != "image/png" {
		t.Fatal(blocks, err)
	}
}
