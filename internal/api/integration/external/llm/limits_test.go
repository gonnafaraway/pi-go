package llm

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestFitHistory(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 100, 60))); err != nil {
		t.Fatal(err)
	}
	b := agent.Block{Type: "image", MIMEType: "image/png", Data: base64.StdEncoding.EncodeToString(buf.Bytes())}
	h := []agent.Message{{Role: "toolResult", Content: []agent.Block{b}}}
	m := catalog.Model{Input: []string{"text", "image"}}
	m.InputLimits.Images = catalog.ImageLimits{
		MaxPerRequest: 1,
		MaxPerMessage: 1,
		Resize:        catalog.Resize{MaxWidth: 50, MaxHeight: 20},
	}
	got, err := fitHistory(h, m)
	if err != nil || len(got[0].Content) != 2 || !strings.Contains(got[0].Content[0].Text, "33x20") ||
		h[0].Content[0].Data != b.Data {
		t.Fatal(got, err)
	}
	if _, err = fitHistory(append(h, h...), m); err == nil {
		t.Fatal("request limit ignored")
	}
	h[0].Content = append(h[0].Content, b)
	if _, err = fitHistory(h, m); err == nil || !strings.Contains(err.Error(), "message") {
		t.Fatal(err)
	}
	if _, err = fitHistory(h, catalog.Model{Input: []string{"text"}}); err == nil {
		t.Fatal("text-only model accepted image")
	}
}
