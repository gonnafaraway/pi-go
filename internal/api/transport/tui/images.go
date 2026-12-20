package tui

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

const imageMarker = "[image]\n"

type picture struct {
	offset             int
	data               string
	size               image.Point
	row, width, height int
	pixels             image.Image
}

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
		size, ok := pictureSize(b)
		if !ok {
			s.transcript.WriteString("[image unavailable]\n")
			continue
		}
		s.pictures = append(s.pictures, picture{offset: s.transcript.Len(), data: b.Data, size: size})
		s.transcript.WriteString(imageMarker)
	}
}

// Only attached bytes are eligible. Text and Markdown cannot create image
// placements, file reads, network requests or terminal control sequences.
func pictureSize(b agent.Block) (image.Point, bool) {
	if len(b.Data) > 8<<20 {
		return image.Point{}, false
	}
	data, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil || http.DetectContentType(data) != b.MIMEType {
		return image.Point{}, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16000000/cfg.Height {
		return image.Point{}, false
	}
	return image.Pt(cfg.Width, cfg.Height), true
}

func (p *picture) layout(row, columns int) {
	scale := min(float64(min(columns, 100))/float64(p.size.X), 40/float64(p.size.Y), 1.0)
	p.row = row
	p.width = max(1, int(math.Round(float64(p.size.X)*scale)))
	p.height = max(1, int(math.Ceil(float64(p.size.Y)*scale/2)))
}

// Keep a textual marker in the searchable transcript. Only the projected
// viewport contains extra rows, recomputed at the current wrap width.
func (s *screen) wrapTranscript(text string) string {
	if len(s.pictures) == 0 {
		return ansi.Hardwrap(text, s.view.Width(), true)
	}
	var out strings.Builder
	line, offset := 0, 0
	for i := range s.pictures {
		p := &s.pictures[i]
		chunk := ansi.Hardwrap(text[offset:p.offset], s.view.Width(), true)
		out.WriteString(chunk)
		line += strings.Count(chunk, "\n")
		p.layout(line, min(s.view.Width(), s.imageWidth()))
		out.WriteString("▧")
		out.WriteString(strings.Repeat("\n", p.height))
		line += p.height
		offset = p.offset + len(imageMarker)
	}
	out.WriteString(ansi.Hardwrap(text[offset:], s.view.Width(), true))
	return out.String()
}

// Decode only visible pictures. Bound retained pixels independently of the
// size of the original upload and release them when the image scrolls away.
func (p *picture) decode() image.Image {
	if p.pixels != nil || p.data == "" {
		return p.pixels
	}
	src, _, err := image.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(p.data)))
	if err != nil || src.Bounds().Size() != p.size {
		p.data = ""
		return nil
	}
	scale := min(1000/float64(p.size.X), 400/float64(p.size.Y), 1.0)
	w := max(1, int(math.Round(float64(p.size.X)*scale)))
	h := max(1, int(math.Round(float64(p.size.Y)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	p.pixels = dst
	return dst
}

func (s *screen) visiblePictures() []tea.Image {
	if s.searching || s.options.HideImages || len(s.pictures) == 0 {
		return nil
	}
	height := s.view.Height()
	if c := s.completion; c != nil {
		height -= min(height, s.completionRows(), len(c.items))
	}
	if height <= 0 {
		return nil
	}
	// The first row belongs to the title. Completion candidates and the
	// editor below the viewport must remain fully interactive.
	padding := s.options.Display.OutputPadding
	clip := image.Rect(padding, 1, s.width-padding, 1+height)
	var visible []tea.Image
	for i := range s.pictures {
		p := &s.pictures[i]
		y := p.row - s.view.YOffset() + 1
		if y+p.height <= clip.Min.Y || y >= clip.Max.Y {
			p.pixels = nil
			continue
		}
		if src := p.decode(); src != nil {
			visible = append(
				visible,
				tea.Image{Image: src, X: padding, Y: y, Width: p.width, Height: p.height, Clip: &clip},
			)
		}
	}
	return visible
}
