package tui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (p palette) markdown(value string) string {
	return markdownRenderer{palette: p, codeIndent: "  "}.render(value)
}

func TestMarkdownBlocks(t *testing.T) {
	p := palette{}
	for _, test := range []struct{ source, plain string }{
		{"# Hello **Pi**\n\n### Title", "Hello Pi\n\n### Title"},
		{"3. alpha\n4. beta", "3. alpha\n4. beta"},
		{"> *Привет* и ~~мир~~", "│ Привет и мир"},
		{"- [x] done\n- [ ] next", "- [x] done\n- [ ] next"},
		{"[docs](https://example.org)", "docs (https://example.org)"},
		{"<https://example.org>", "https://example.org"},
		{"![cat](https://example.org/cat.png)", "[image: cat]"},
		{"**strong *nested*** &amp; `**literal**`", "strong nested & **literal**"},
		{"a<!--hidden-->b", "ab"},
		{"```go\n**raw**\n```", "```go\n  **raw**\n```"},
		{"- outer\n  - inner", "- outer\n  - inner"},
	} {
		if got := ansi.Strip(p.markdown(test.source)); got != test.plain {
			t.Errorf("%q => %q, want %q", test.source, got, test.plain)
		}
	}
}

func TestMarkdownTable(t *testing.T) {
	plain := ansi.Strip(palette{}.markdown("| 文件 | **Тест** |\n| --- | ---: |\n| a | 7 |"))
	rows := strings.Split(plain, "\n")
	if len(rows) != 3 || !strings.Contains(rows[2], "   7 ") || !strings.Contains(rows[0], "Тест") {
		t.Fatal(plain)
	}
	for _, row := range rows {
		if ansi.StringWidth(row) != ansi.StringWidth(rows[0]) {
			t.Fatal("misaligned table", plain)
		}
	}
}

func TestMarkdownPlainTextAndControls(t *testing.T) {
	p := palette{}
	value := strings.Repeat("x", 1<<20)
	if p.markdown(value) != value {
		t.Error("long plain text changed")
	}
	if got := p.markdown("&#27;]52;test&#7;"); strings.ContainsAny(got, "\x1b\a") {
		t.Fatal("decoded escape sequence")
	}
}

func TestImagePreview(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	b := agent.Block{Type: "image", MIMEType: "image/png", Data: base64.StdEncoding.EncodeToString(buf.Bytes())}
	size, ok := pictureSize(b)
	if !ok || size != image.Pt(4, 2) {
		t.Fatal(size, ok)
	}
	p := picture{data: b.Data, size: size}
	p.layout(0, 2)
	if p.width != 2 || p.height != 1 || p.decode().At(0, 0) != (color.RGBA{R: 255, A: 255}) {
		t.Fatal("invalid image placement")
	}
	s := screen{width: 80}
	s.options.HideImages = true
	s.showAttachments([]agent.Block{b})
	if got := ansi.Strip(s.transcript.String()); got != "[image]\n" {
		t.Fatal(got)
	}
	b.MIMEType = "image/jpeg"
	if _, ok := pictureSize(b); ok {
		t.Error("MIME mismatch not rejected")
	}
	b.Data = "malformed"
	if _, ok := pictureSize(b); ok {
		t.Error("invalid data accepted")
	}
}
