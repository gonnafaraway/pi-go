package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (s *screen) imageWidth() int {
	if s.options.ImageWidthCells <= 0 {
		return 60
	}
	return s.options.ImageWidthCells
}

func (s *screen) showAttachments(blocks []agent.Block) {
	for _, b := range blocks {
		if b.Type != "image" {
			continue
		}
		if s.options.HideImages {
			s.transcript.WriteString(s.colors.style("muted").Render("[image]") + "\n")
			continue
		}
		s.transcript.WriteString(imagePreview(b, min(s.imageWidth(), s.width), s.dark))
		s.transcript.WriteByte('\n')
	}
}

// Render half-block cells so scrolling and search work in the text viewport.
// Only decode attached bytes, never fetch a path or URL found in the message.
func imagePreview(b agent.Block, width int, dark bool) string {
	const fallback = "[image unavailable]"
	if width < 1 || len(b.Data) > 8<<20 {
		return fallback
	}
	data, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil || http.DetectContentType(data) != b.MIMEType {
		return fallback
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16000000/cfg.Height {
		return fallback
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fallback
	}

	scale := min(float64(min(width, 100))/float64(cfg.Width), 40/float64(cfg.Height), 1.0)
	w := max(1, int(math.Round(float64(cfg.Width)*scale)))
	h := max(1, int(math.Round(float64(cfg.Height)*scale)))
	mat := color.White
	if dark {
		mat = color.Black
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h+h%2))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(mat), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, image.Rect(0, 0, w, h), src, src.Bounds(), draw.Over, nil)
	return renderPixels(dst)
}

func renderPixels(src *image.RGBA) string {
	var out strings.Builder
	bounds := src.Bounds()
	for y := 0; y < bounds.Dy(); y += 2 {
		if y != 0 {
			out.WriteByte('\n')
		}
		var fg, bg color.RGBA
		for x := 0; x < bounds.Dx(); x++ {
			top, bottom := src.RGBAAt(x, y), src.RGBAAt(x, y+1)
			if x == 0 || top != fg || bottom != bg {
				_, _ = fmt.Fprintf(
					&out,
					"\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm",
					top.R,
					top.G,
					top.B,
					bottom.R,
					bottom.G,
					bottom.B,
				)
				fg, bg = top, bottom
			}
			out.WriteRune('▀')
		}
		out.WriteString("\x1b[0m")
	}
	return out.String()
}
