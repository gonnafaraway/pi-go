package attachment

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestTallImage(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1200, 9000))); err != nil {
		t.Fatal(err)
	}
	b, note, err := Prepare(buf.Bytes(), "image/png")
	if err != nil || !strings.Contains(note, "original 1200x9000, displayed at 267x2000") || len(b.Data) > maxEncoded {
		t.Fatal(note, err)
	}
	raw, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 267 || cfg.Height != 2000 {
		t.Fatal(cfg, err)
	}
	if _, _, err = Prepare(raw, "image/jpeg"); err == nil {
		t.Fatal("MIME mismatch accepted")
	}
}
