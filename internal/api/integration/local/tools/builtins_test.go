package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/bmp"
)

func TestReadBitmap(t *testing.T) {
	t.Chdir(t.TempDir())
	var data bytes.Buffer
	if err := bmp.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("pixels", data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := set.ExecuteContent(t.Context(), "read", json.RawMessage(`{"path":"pixels"}`))
	if err != nil || len(blocks) != 2 || !strings.Contains(blocks[0].Text, "image/bmp") ||
		blocks[1].MIMEType != "image/png" {
		t.Fatal(blocks, err)
	}
}

func TestFindDefaultLimit(t *testing.T) {
	dir := t.TempDir()
	for i := range 1001 {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("d%04d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	out, err := search(t.Context(), "find", args{Pattern: "d*", Path: dir})
	if err != nil || !strings.Contains(out, "1000 results limit reached") || strings.Count(out, "/\n") != 1000 {
		t.Fatal(err, len(out), out[max(0, len(out)-100):])
	}
}

func TestBuiltinSchemasAreIndependent(t *testing.T) {
	a, err := New("bash", "")
	if err != nil {
		t.Fatal(err)
	}
	delete(a.defs[0].Parameters, "properties")
	b, err := New("bash", "")
	if err != nil || b.defs[0].Parameters["properties"] == nil {
		t.Fatal(err)
	}
}
